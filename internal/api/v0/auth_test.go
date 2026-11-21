package v0

import (
	"auth-service/internal/api/v0/mocks"
	"auth-service/internal/model"
	"auth-service/internal/service/auth"
	"auth-service/internal/storage"
	"auth-service/pkg/audit"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

func TestNewAuthHandler(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		opts      func(t *testing.T, ctrl *gomock.Controller) []authHandlerOption
		checkWant func(t *testing.T, authHandler *AuthHandler)
		wantErr   require.ErrorAssertionFunc
	}{
		{
			name: "success",
			opts: func(t *testing.T, ctrl *gomock.Controller) []authHandlerOption {
				t.Helper()

				return []authHandlerOption{
					WithAuthService(mocks.NewMockauthSerivce(ctrl)),
				}
			},
			checkWant: func(t *testing.T, authHandler *AuthHandler) {
				t.Helper()

				require.NotNil(t, authHandler)
				require.NotNil(t, authHandler.authSerivce)
			},
			wantErr: require.NoError,
		},
		{
			name: "error case: auth service is required",
			opts: func(t *testing.T, ctrl *gomock.Controller) []authHandlerOption {
				t.Helper()

				return []authHandlerOption{}
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "auth service is required")
			},
			checkWant: func(t *testing.T, authHandler *AuthHandler) {
				t.Helper()

				require.Nil(t, authHandler)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			opts := tt.opts(t, ctrl)
			authHandler, err := NewAuthHandler(opts...)
			tt.wantErr(t, err)

			tt.checkWant(t, authHandler)
		})
	}
}

//nolint:funlen,dupl // длинный тест - ничего страшного; похожие тест-кейсы
func TestAuthHandler_Login(t *testing.T) {
	t.Parallel()

	type wantResponse struct {
		status int
		errMsg string
		resp   *model.LoginResponse
	}

	tests := []struct {
		name       string
		body       model.LoginRequest
		checkWant  func(actual wantResponse)
		setupMocks func(t *testing.T, authSvc *mocks.MockauthSerivce)
	}{
		{
			name: "success",
			body: model.LoginRequest{
				GrantType:    model.ClientCredentialsGrantType,
				ClientID:     "client_id",
				ClientSecret: "client_secret",
				Scope:        model.BotScope,
			},
			setupMocks: func(t *testing.T, authSvc *mocks.MockauthSerivce) {
				t.Helper()

				authSvc.EXPECT().Login(gomock.Any(), gomock.Any()).Return(model.LoginResponse{
					AccessToken: "access_token",
					TokenType:   model.BearerTokenType,
					ExpiresIn:   1000,
					Scope:       model.BotScope,
				}, nil)
			},
			checkWant: func(actual wantResponse) {
				t.Helper()

				require.Equal(t, http.StatusOK, actual.status)
				require.Equal(t, "access_token", actual.resp.AccessToken)
				require.Equal(t, model.BearerTokenType, actual.resp.TokenType)
				require.Equal(t, 1000, actual.resp.ExpiresIn)
			},
		},
		{
			name: "error case: invalid grant type",
			body: model.LoginRequest{
				GrantType: "invalid_grant_type",
			},
			setupMocks: func(t *testing.T, authSvc *mocks.MockauthSerivce) {
				t.Helper()

				authSvc.EXPECT().Login(gomock.Any(), gomock.Any()).Return(model.LoginResponse{}, auth.ErrInvalidGrantType)
			},
			checkWant: func(actual wantResponse) {
				t.Helper()

				require.Equal(t, http.StatusBadRequest, actual.status)
				require.Equal(t, "invalid grant type", actual.errMsg)
			},
		},
		{
			name: "error case: invalid client",
			body: model.LoginRequest{
				GrantType:    model.ClientCredentialsGrantType,
				ClientID:     "invalid_client_id",
				ClientSecret: "client_secret",
				Scope:        model.BotScope,
			},
			setupMocks: func(t *testing.T, authSvc *mocks.MockauthSerivce) {
				t.Helper()

				authSvc.EXPECT().Login(gomock.Any(), gomock.Any()).Return(model.LoginResponse{}, storage.ErrNotFound)
			},
			checkWant: func(actual wantResponse) {
				t.Helper()

				require.Equal(t, http.StatusUnauthorized, actual.status)
				require.Equal(t, "invalid client", actual.errMsg)
			},
		},
		{
			name: "error case: inactive client",
			body: model.LoginRequest{
				GrantType:    model.ClientCredentialsGrantType,
				ClientID:     "client_id",
				ClientSecret: "client_secret",
				Scope:        model.BotScope,
			},
			setupMocks: func(t *testing.T, authSvc *mocks.MockauthSerivce) {
				t.Helper()

				authSvc.EXPECT().Login(gomock.Any(), gomock.Any()).Return(model.LoginResponse{}, auth.ErrInactiveClient)
			},
			checkWant: func(actual wantResponse) {
				t.Helper()

				require.Equal(t, http.StatusUnauthorized, actual.status)
				require.Equal(t, "client is inactive", actual.errMsg)
			},
		},
		{
			name: "error case: invalid client secret",
			body: model.LoginRequest{
				GrantType:    model.ClientCredentialsGrantType,
				ClientID:     "client_id",
				ClientSecret: "invalid_client_secret",
				Scope:        model.BotScope,
			},
			setupMocks: func(t *testing.T, authSvc *mocks.MockauthSerivce) {
				t.Helper()

				authSvc.EXPECT().Login(gomock.Any(), gomock.Any()).Return(model.LoginResponse{}, auth.ErrInvalidSecret)
			},
			checkWant: func(actual wantResponse) {
				t.Helper()

				require.Equal(t, http.StatusUnauthorized, actual.status)
				require.Equal(t, "invalid client secret", actual.errMsg)
			},
		},
		{
			name: "error case: invalid scope",
			body: model.LoginRequest{
				GrantType:    model.ClientCredentialsGrantType,
				ClientID:     "client_id",
				ClientSecret: "client_secret",
				Scope:        "invalid_scope",
			},
			setupMocks: func(t *testing.T, authSvc *mocks.MockauthSerivce) {
				t.Helper()

				authSvc.EXPECT().Login(gomock.Any(), gomock.Any()).Return(model.LoginResponse{}, auth.ErrInvalidScope)
			},
			checkWant: func(actual wantResponse) {
				t.Helper()

				require.Equal(t, http.StatusForbidden, actual.status)
				require.Equal(t, "invalid scope", actual.errMsg)
			},
		},
		{
			name: "error case: internal server error",
			body: model.LoginRequest{
				GrantType:    model.ClientCredentialsGrantType,
				ClientID:     "client_id",
				ClientSecret: "client_secret",
				Scope:        model.BotScope,
			},
			setupMocks: func(t *testing.T, authSvc *mocks.MockauthSerivce) {
				t.Helper()

				authSvc.EXPECT().Login(gomock.Any(), gomock.Any()).Return(model.LoginResponse{}, errors.New("internal server error"))
			},
			checkWant: func(actual wantResponse) {
				t.Helper()

				require.Equal(t, http.StatusInternalServerError, actual.status)
				require.Equal(t, "internal server error", actual.errMsg)
			},
		},
		{
			name: "error case: empty login request",
			body: model.LoginRequest{},
			setupMocks: func(t *testing.T, authSvc *mocks.MockauthSerivce) {
				t.Helper()

				authSvc.EXPECT().Login(gomock.Any(), gomock.Any()).Return(model.LoginResponse{}, auth.ErrEmptyLoginRequest)
			},
			checkWant: func(actual wantResponse) {
				t.Helper()

				require.Equal(t, http.StatusBadRequest, actual.status)
				require.Equal(t, "empty login request", actual.errMsg)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			authSvc := mocks.NewMockauthSerivce(ctrl)
			tt.setupMocks(t, authSvc)

			authHandler, err := NewAuthHandler(WithAuthService(authSvc))
			require.NoError(t, err)

			e := echo.New()

			bodyBytes, err := json.Marshal(tt.body) //nolint:gosec // это тест
			require.NoError(t, err)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/login", bytes.NewReader(bodyBytes))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)

			ctx := withUserID(req.Context(), uuid.New().String())

			req = req.WithContext(ctx)

			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			err = testAuditMiddleware(t).AuditLogin(authHandler.Login)(c)
			require.NoError(t, err)

			body := rec.Body.Bytes()

			// Пытаемся распарсить ошибку (если она есть).
			var errResp map[string]string

			_ = json.Unmarshal(body, &errResp)

			resp := &model.LoginResponse{}

			err = json.Unmarshal(body, &resp)
			require.NoError(t, err)

			actual := wantResponse{
				status: rec.Code,
				errMsg: errResp["error"],
				resp:   resp,
			}

			tt.checkWant(actual)
		})
	}
}

func TestLoginRequest_InvalidBody(t *testing.T) {
	t.Parallel()

	e := echo.New()

	body := `
	{
		"grant_type": "client_credentials",
		"client_id": "client_id",
		"client_secret": "client_secret",
		"scope": "bot",
	}
	`

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/login", bytes.NewBufferString(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	authSvc := mocks.NewMockauthSerivce(ctrl)

	authHandler, err := NewAuthHandler(WithAuthService(authSvc))
	require.NoError(t, err)

	ctx := withUserID(req.Context(), uuid.New().String())

	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err = testAuditMiddleware(t).AuditLogin(authHandler.Login)(c)
	require.NoError(t, err)

	// Пытаемся распарсить ошибку (если она есть).
	var errResp map[string]string

	respBody := rec.Body.Bytes()

	_ = json.Unmarshal(respBody, &errResp)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "cannot bind request", errResp["error"])
}

func TestAuditLogin(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		ctxErr error
		want   string
	}{
		{"response failure", nil, "response_write_failed:true"},
		{"canceled", context.Canceled, "context_error:canceled"},
		{"deadline", context.DeadlineExceeded, "context_error:deadline_exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()

			switch tc.ctxErr {
			case context.Canceled:
				canceled, cancel := context.WithCancel(ctx)
				cancel()

				ctx = canceled
			case context.DeadlineExceeded:
				expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()

				ctx = expired
			}

			var out bytes.Buffer

			sink := &captureDecisionAudit{}
			sender, err := audit.NewSender(audit.WithClient(sink), audit.WithTopic("test"))
			require.NoError(t, err)

			source := audit.NewAuditor(audit.WithSender(sender), audit.WithDeliveryTimeout(time.Second), audit.WithOutput(&out), audit.WithHook(ConnectionHook))
			mw := MiddlewareHandler{requestAuditor: source}
			id := uuid.NewString()
			r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(`{"client_secret":"private-922",`))
			r.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			r.Header.Set(echo.HeaderXRequestID, id)
			c := echo.New().NewContext(r, brokenDecisionWriter{httptest.NewRecorder()})

			err = mw.AuditLogin((&AuthHandler{}).Login)(c)
			require.Error(t, err)

			require.Len(t, sink.events, 1)
			require.True(t, sink.liveWithDeadline)
			require.NotContains(t, out.String()+string(sink.events[0]), "private")
			require.Contains(t, out.String(), tc.want)
			require.Contains(t, out.String(), "response_write_failed:true")
			require.Contains(t, out.String(), "stage:decode_request")

			var event map[string]any
			require.NoError(t, json.Unmarshal(sink.events[0], &event))
			require.Subset(t, event, map[string]any{"status": "failed", "level": "debug", "kind": "validation", "error_code": "VALIDATION_FAILED", "request_id": id, "cause": "cannot bind request"})
		})
	}
}

func TestLoginWithoutEvent(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	h := &AuthHandler{}

	require.NoError(t, h.Login(c))
	require.Equal(t, http.StatusInternalServerError, rec.Code)

	mw := MiddlewareHandler{requestAuditor: audit.NewAuditor(audit.WithOutput(brokenDecisionWriter{rec}))}
	err := mw.AuditLogin(func(echo.Context) error {
		t.Fatal("login called after local audit failure")
		return nil
	})(c)
	require.ErrorIs(t, err, audit.ErrMissingAttempt)
	require.ErrorIs(t, err, audit.ErrLocalWrite)
}
