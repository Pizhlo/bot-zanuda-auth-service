package v0

import (
	"auth-service/internal/model"
	"auth-service/internal/service/auth"
	"auth-service/internal/storage"
	"auth-service/pkg/audit"
	"context"
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/sirupsen/logrus"
)

// AuthHandler хендлер для авторизации.
type AuthHandler struct {
	authSerivce authSerivce
}

//go:generate mockgen -source=auth.go -destination=mocks/auth_svc_mock.go -package=mocks authSerivce
type authSerivce interface {
	Login(context.Context, model.LoginRequest) (model.LoginResponse, error)
}

type authHandlerOption func(*AuthHandler)

// WithAuthService устанавливает сервис авторизации.
func WithAuthService(auth authSerivce) authHandlerOption {
	return func(h *AuthHandler) {
		h.authSerivce = auth
	}
}

// NewAuthHandler создает новый хендлер для авторизации.
func NewAuthHandler(opts ...authHandlerOption) (*AuthHandler, error) {
	h := &AuthHandler{}

	for _, opt := range opts {
		opt(h)
	}

	if h.authSerivce == nil {
		return nil, errors.New("auth service is required")
	}

	logrus.Info("created auth handler")

	return h, nil
}

// Login проверяет корректность полученных данных и отправляет в ответ JWT-токен.
func (s *AuthHandler) Login(c echo.Context) (err error) {
	ctx := c.Request().Context()

	a := audit.Current(ctx, auth.OperationLogin)
	if a == nil {
		return errResponse(c, http.StatusInternalServerError, audit.ErrMissingAttempt)
	}

	defer recordResponseWriteFailure(a, c.Response(), &err)

	a.At(audit.StageDecodeRequest.String())

	var req model.LoginRequest

	if err := c.Bind(&req); err != nil {
		a.NoteCancellation(err)
		a.Fail(audit.ErrCodeValidationFailed, audit.KindValidation, audit.ErrLevelDebug, "Invalid login body", errors.New("cannot bind request"))

		return c.JSON(http.StatusBadRequest, map[string]string{"error": "cannot bind request"})
	}

	resp, err := s.authSerivce.Login(ctx, req)
	if err != nil {
		a.NoteCancellation(err)
		a.Fail(audit.ErrInternalServerError, audit.KindInternal, audit.ErrLevelError, "Login failed", nil)

		if errors.Is(err, auth.ErrInvalidGrantType) {
			return errResponse(c, http.StatusBadRequest, err)
		}

		if errors.Is(err, storage.ErrNotFound) {
			return errResponse(c, http.StatusUnauthorized, errors.New("invalid client"))
		}

		if errors.Is(err, auth.ErrInactiveClient) {
			return errResponse(c, http.StatusUnauthorized, err)
		}

		if errors.Is(err, auth.ErrInvalidSecret) {
			return errResponse(c, http.StatusUnauthorized, err)
		}

		if errors.Is(err, auth.ErrInvalidScope) {
			return errResponse(c, http.StatusForbidden, err)
		}

		if errors.Is(err, auth.ErrEmptyLoginRequest) {
			return errResponse(c, http.StatusBadRequest, err)
		}

		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal server error"})
	}

	a.At(audit.StageWriteResponse.String())

	return c.JSON(http.StatusOK, resp)
}
