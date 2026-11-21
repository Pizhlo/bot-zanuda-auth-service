package auth

import (
	"auth-service/internal/model"
	db "auth-service/internal/storage"
	"auth-service/internal/storage/vault"
	"auth-service/pkg/audit"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	// ErrInactiveClient возвращается, если клиент не активен.
	ErrInactiveClient = errors.New("client is inactive")
	// ErrInvalidSecret возвращается, если секрет клиента не совпадает с хранимым в Vault.
	ErrInvalidSecret = errors.New("invalid client secret")
	// ErrClientSecretNotFound возвращается, если секрет клиента не найден в Vault.
	ErrClientSecretNotFound = errors.New("client secret not found in vault")
	// ErrInvalidScope возвращается, если scope не соответствует разрешенным scopes из БД.
	ErrInvalidScope = errors.New("invalid scope")
	// ErrInvalidGrantType возвращается, если grant type неверный.
	ErrInvalidGrantType = errors.New("invalid grant type")
	// ErrEmptyLoginRequest возвращается, если запрос на авторизацию пуст.
	ErrEmptyLoginRequest = errors.New("empty login request")
)

const internalAPIAudience = "zanuda-internal-api"

// OperationLogin объединяет проверку параметров, секрета и выдачу JWT.
const OperationLogin = "auth-service.login"

// loginFields оставляет только короткие имена и списки прав. Параметры запроса
// не удостоверяют личность. Секрет и произвольный текст в аудит не попадают.
func loginFields(req model.LoginRequest) audit.EventContext {
	fields := audit.EventContext{}

	for key, value := range map[string]string{
		"grant_type": string(req.GrantType), "client_id": req.ClientID, "scope": string(req.Scope),
	} {
		if safeLoginValue(value, req.ClientSecret) {
			fields[key] = value
		}
	}

	return fields
}

func safeLoginValue(value, secret string) bool {
	if len(value) > 128 || (secret != "" && strings.Contains(value, secret)) {
		return false
	}

	for _, ch := range value {
		letter := ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z'

		digit := ch >= '0' && ch <= '9'
		if !letter && !digit && !strings.ContainsRune("_-: ", ch) {
			return false
		}
	}

	return true
}

// Login проверяет grant type и вызывает соответствующую функцию.
// Допустимые grant type:
//
//   - ClientCredentialsGrantType
func (s *Service) Login(ctx context.Context, req model.LoginRequest) (model.LoginResponse, error) {
	a := audit.Current(ctx, OperationLogin)
	if a == nil {
		return model.LoginResponse{}, audit.ErrMissingAttempt
	}

	a.At(audit.StageValidateRequest.String())
	a.Context(loginFields(req))

	switch req.GrantType {
	case model.ClientCredentialsGrantType:
		return s.loginWithClientCredentials(ctx, req)
	default:
		if req.IsEmpty() {
			a.Fail(audit.ErrCodeEmptyLoginRequest, audit.KindValidation, audit.ErrLevelWarn, "got empty body in login request", ErrEmptyLoginRequest)
			return model.LoginResponse{}, ErrEmptyLoginRequest
		}

		a.Fail(audit.ErrCodeInvalidGrantType, audit.KindValidation, audit.ErrLevelWarn, "Unsupported grant type", ErrInvalidGrantType)

		return model.LoginResponse{}, ErrInvalidGrantType
	}
}

func (s *Service) loginWithClientCredentials(ctx context.Context, req model.LoginRequest) (model.LoginResponse, error) {
	a := audit.Current(ctx, OperationLogin)
	a.At("identify_client")

	client, err := s.validateClient(ctx, req.ClientID)
	if err != nil {
		a.NoteCancellation(err)

		switch {
		case errors.Is(err, ErrInactiveClient):
			a.Fail(audit.ErrCodeInactiveClient, audit.KindDomain, audit.ErrLevelError, "client is inactive", ErrInactiveClient)
		case errors.Is(err, db.ErrNotFound):
			a.Fail(audit.ErrCodeServiceNotFound, audit.KindDomain, audit.ErrLevelError, "unknown service client. Service client not found (invalid client_id?)", db.ErrNotFound)
		default:
			a.Fail(audit.ErrCodeServiceUnavailable, audit.KindInfra, audit.ErrLevelError, "Service client registry unavailable", nil)
		}

		return model.LoginResponse{}, err
	}

	a.At("verify_secret")

	if err := s.validateSecret(req.ClientID, req.ClientSecret); err != nil {
		a.NoteCancellation(err)

		switch {
		case errors.Is(err, ErrClientSecretNotFound):
			a.Fail(audit.ErrCodeVaultSecretNotFound, audit.KindInfra, audit.ErrLevelError, "vault secret not found", ErrClientSecretNotFound)
			return model.LoginResponse{}, ErrInvalidSecret
		case errors.Is(err, ErrInvalidSecret):
			a.Fail(audit.ErrCodeInvalidSecret, audit.KindDomain, audit.ErrLevelWarn, "invalid client secret", ErrInvalidSecret)
		default:
			a.Fail(audit.ErrCodeServiceUnavailable, audit.KindInfra, audit.ErrLevelError, "Could not read client secret from Vault", nil)
		}

		return model.LoginResponse{}, err
	}

	if safeLoginValue(req.ClientID, req.ClientSecret) {
		a.Context(audit.EventContext{audit.KeyCaller: req.ClientID})
	}

	a.At("validate_scope")

	scope, err := s.validateAndGetScopes(client.Scopes, string(req.Scope))
	if err != nil {
		a.Fail(audit.ErrCodeInvalidScope, audit.KindValidation, audit.ErrLevelError, "Requested scope is not allowed", ErrInvalidScope)
		return model.LoginResponse{}, ErrInvalidScope
	}

	return s.issueToken(a, req, strings.Join(scope, " "), s.generateToken)
}

func (s *Service) issueToken(a *audit.Attempt, req model.LoginRequest, scope string, sign func(tokenClaims) (string, error)) (model.LoginResponse, error) {
	a.At("generate_token")

	if safeLoginValue(scope, req.ClientSecret) {
		a.Context(audit.EventContext{"effective_scope": scope})
	}

	now := time.Now()

	token, err := sign(tokenClaims{
		Scope: scope,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.issuer,
			Subject:   req.ClientID,
			Audience:  []string{internalAPIAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.tokenDuration)),
		},
	})
	if err != nil {
		a.Fail(audit.ErrCodeTokenGenerationFailed, audit.KindInternal, audit.ErrLevelError, "Could not sign access token", nil)
		return model.LoginResponse{}, err
	}

	return model.LoginResponse{
		AccessToken: token,
		TokenType:   model.BearerTokenType,
		ExpiresIn:   int(s.tokenDuration.Seconds()),
		Scope:       model.Scope(scope),
	}, nil
}

// validateClient проверяет существование и активность клиента.
func (s *Service) validateClient(ctx context.Context, clientID string) (*model.ServiceClient, error) {
	client, err := s.storage.GetServiceClient(ctx, clientID)
	if err != nil {
		return nil, err
	}

	if !client.IsActive {
		return nil, ErrInactiveClient
	}

	return &client, nil
}

// validateSecret проверяет секрет из Vault.
func (s *Service) validateSecret(clientID string, clientSecret string) error {
	vaultSecret, err := s.vaultClient.GetClientSecret(clientID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrClientSecretNotFound
		}

		if errors.Is(err, vault.ErrClientSecretNotFound) {
			return ErrClientSecretNotFound
		}

		return err
	}

	if vaultSecret == "" {
		return ErrClientSecretNotFound
	}

	if subtle.ConstantTimeCompare([]byte(clientSecret), []byte(vaultSecret)) != 1 {
		return ErrInvalidSecret
	}

	return nil
}

// validateAndGetScopes возвращает валидные scopes.
func (s *Service) validateAndGetScopes(clientScopes []string, reqScope string) ([]string, error) {
	var scope []string

	if reqScope == "" {
		scope = clientScopes
	} else {
		var err error

		scope, err = validateScopes(clientScopes, reqScope)
		if err != nil {
			return nil, ErrInvalidScope
		}
	}

	return scope, nil
}

func validateScopes(allowed []string, requestedStr string) ([]string, error) {
	requested := parseScopes(requestedStr)

	// если клиент не просил scope вообще – выдать все разрешённые
	if len(requested) == 0 {
		return allowed, nil
	}

	for _, s := range requested {
		if !HasScope(allowed, s) {
			return nil, fmt.Errorf("invalid_scope: '%s' is not allowed", s)
		}
	}

	return requested, nil
}

// HasScope проверяет полное имя одного разрешения без учёта регистра.
// При выдаче и проверке JWT написание самих разрешений не меняется.
func HasScope(allowed []string, s string) bool {
	for _, a := range allowed {
		if strings.EqualFold(a, s) {
			return true
		}
	}

	return false
}

func parseScopes(scopeStr string) []string {
	if scopeStr == "" {
		return nil
	}

	parts := strings.Fields(scopeStr) // режет по пробелам и табам

	return parts
}
