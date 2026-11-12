package server

import (
	handlerV0 "auth-service/internal/api/v0"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/labstack/echo-contrib/echoprometheus"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sirupsen/logrus"
	echoSwagger "github.com/swaggo/echo-swagger"
)

// Server - сервер.
// Содержит порт, эхо сервер, логгер и хендлеры.
// Связующее звено между эхо сервером и хендлерами.
type Server struct {
	port            int
	shutdownTimeout time.Duration

	e *echo.Echo

	api struct {
		h0         handler
		middleware middlewareHandler
	}
}

//go:generate mockgen -source=server.go -destination=mocks/handler_mock.go -package=mocks handler
type handler interface {
	healthHandler
	versionHandler
	notesEditor
	authHandler
	resourcesEditor
}

type versionHandler interface {
	// Version возвращает версию апи хендлера, чтобы нельзя было использовать хендлер не той версии.
	Version() string
}

type authHandler interface {
	// Login проверяет корректность полученных данных и отправляет в ответ JWT-токен.
	Login(c echo.Context) error
}

type healthHandler interface {
	Health(c echo.Context) error
}

type resourcesEditor interface {
	// UpdateResource обновляет ресурс.
	UpdateResource(c echo.Context) error
	// CheckDecision проверяет решение.
	CheckDecision(c echo.Context) error
}

type notesEditor interface {
	// FilterNotes фильтрует входящий список заметок, возвращая только те, которые доступны пользователю
	// согласно политикам.
	FilterNotes(c echo.Context) error
}

type middlewareHandler interface {
	AuditDecision(next echo.HandlerFunc) echo.HandlerFunc
	AuditLogin(next echo.HandlerFunc) echo.HandlerFunc
	AuditNotesFilter(next echo.HandlerFunc) echo.HandlerFunc
	AuditResourceUpdate(next echo.HandlerFunc) echo.HandlerFunc
	// CheckToken применяет требования маршрута к сервисному JWT.
	CheckToken(contract handlerV0.TokenContract) echo.MiddlewareFunc
}

// Option - опция для настройки сервера.
type Option func(*Server)

// WithPort - устанавливает порт сервера.
func WithPort(port int) Option {
	return func(s *Server) {
		s.port = port
	}
}

// WithShutdownTimeout - устанавливает таймаут graceful shutdown.
func WithShutdownTimeout(shutdownTimeout time.Duration) Option {
	return func(s *Server) {
		s.shutdownTimeout = shutdownTimeout
	}
}

// WithHandlerV0 - устанавливает хендлер версии 0.
func WithHandlerV0(handler handler) Option {
	return func(s *Server) {
		s.api.h0 = handler
	}
}

// WithMiddlewareHandler устанавливает хендлер для использования middleware.
func WithMiddlewareHandler(h middlewareHandler) Option {
	return func(s *Server) {
		s.api.middleware = h
	}
}

// New - создает новый сервер. Принимает опции для настройки сервера.
// Доступные опции:
//
//   - WithPort - устанавливает порт сервера.
//   - WithHandlerV0 - устанавливает хендлер версии 0.
//   - WithShutdownTimeout - устанавливает таймаут graceful shutdown.
//   - WithMiddlewareHandler - устанавливает хендлер для использования middleware.
func New(opts ...Option) (*Server, error) {
	s := &Server{}
	for _, opt := range opts {
		opt(s)
	}

	if s.port == 0 {
		return nil, fmt.Errorf("port is required")
	}

	if s.api.h0 == nil {
		return nil, fmt.Errorf("handler is required")
	}

	if s.shutdownTimeout == 0 {
		return nil, fmt.Errorf("shutdown timeout is required")
	}

	if s.api.middleware == nil {
		return nil, fmt.Errorf("middleware handler is required")
	}

	if !checkHandlerVersion(s.api.h0, handlerV0.Version0) {
		return nil, fmt.Errorf("expected handler version is %s, got %s", handlerV0.Version0, s.api.h0.Version())
	}

	return s, nil
}

func checkHandlerVersion(h versionHandler, expectedVersion string) bool {
	return h.Version() == expectedVersion
}

// Start - запускает сервер. Создает маршруты и запускает сервер.
// Принимает контекст для graceful shutdown.
func (s *Server) Start(ctx context.Context) error {
	if err := s.createRoutes(); err != nil {
		return err
	}

	// запускаем сервер в отдельной горутине
	errChan := make(chan error, 1)

	go func() {
		errChan <- s.e.Start(fmt.Sprintf(":%d", s.port))
	}()

	// ждем либо ошибку запуска, либо отмену контекста
	select {
	case err := <-errChan:
		return err
	case <-ctx.Done():
		// контекст отменен - делаем graceful shutdown
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.shutdownTimeout)
		defer cancel()

		logrus.WithFields(logrus.Fields{
			"port":            s.port,
			"shutdownTimeout": s.shutdownTimeout,
		}).Info("shutting down server")

		return s.e.Shutdown(shutdownCtx)
	}
}

func (s *Server) createRoutes() error {
	e := echo.New()
	e.HTTPErrorHandler = handlerV0.DecisionHTTPErrorHandler

	e.GET("/swagger/*", echoSwagger.WrapHandler)

	skipper := func(c echo.Context) bool {
		return strings.Contains(c.Request().URL.Path, "swagger")
	}

	e.Use(middleware.RecoverWithConfig(middleware.RecoverConfig{Skipper: skipper}))

	// Каждый сервер регистрирует собственные HTTP-метрики. Системные и прикладные
	// метрики глобального реестра также доступны по прежнему маршруту.
	registry := prometheus.NewRegistry()
	gatherers := prometheus.Gatherers{prometheus.DefaultGatherer, registry}
	metrics := promhttp.HandlerFor(gatherers, promhttp.HandlerOpts{DisableCompression: true})
	e.GET("/metrics", echo.WrapHandler(promhttp.InstrumentMetricHandler(registry, metrics)))

	api := e.Group("api/")

	api.Use(handlerV0.FillCtx)

	apiv0 := api.Group("v0/")

	apiv0.GET("health", s.api.h0.Health)

	auth := apiv0.Group("auth/")

	login := auth.POST("login", s.api.h0.Login)

	resourceToken := s.api.middleware.CheckToken(handlerV0.ResourceToken)
	notes := auth.POST("notes/filter", s.api.h0.FilterNotes, resourceToken)

	resources := apiv0.Group("resources/")
	update := resources.POST("update", s.api.h0.UpdateResource, resourceToken)
	// Неизвестные пути этой группы проходят ту же проверку токена перед ответом 404.
	missingResource := resources.RouteNotFound("", echo.NotFoundHandler, resourceToken)
	missingResourcePath := resources.RouteNotFound("/*", echo.NotFoundHandler, resourceToken)

	decisions := apiv0.Group("decisions/")
	check := decisions.POST("check", s.api.h0.CheckDecision, s.api.middleware.CheckToken(handlerV0.DecisionToken))

	// Echo уже выбрал маршрут. Сначала открываем аудит пользовательской операции,
	// затем выполняем общие middleware, проверку токена и обработчик.
	e.Use(auditMatchedRequests(map[*echo.Route]echo.MiddlewareFunc{
		login:               s.api.middleware.AuditLogin,
		notes:               s.api.middleware.AuditNotesFilter,
		update:              s.api.middleware.AuditResourceUpdate,
		missingResource:     s.api.middleware.AuditResourceUpdate,
		missingResourcePath: s.api.middleware.AuditResourceUpdate,
		check:               s.api.middleware.AuditDecision,
	}))
	e.Use(requestLogger())
	// Сохраняем префикс webserver_ у опубликованных HTTP-метрик.
	e.Use(echoprometheus.NewMiddlewareWithConfig(echoprometheus.MiddlewareConfig{Subsystem: "webserver", Registerer: registry}))

	s.e = e

	if len(s.e.Routes()) == 0 {
		return errors.New("no routes initialized")
	}

	logrus.WithField("routes", len(e.Routes())).WithField("port", s.port).Info("routes initialized")

	return nil
}

// auditMatchedRequests запускает аудит операции, выбранной маршрутизатором Echo.
// Глобальный middleware Echo видит шаблон выбранного маршрута до логирования и метрик.
// Так отказ до входа в обработчик всё равно завершит событие. Обычный маршрут совпадает
// по шаблону и HTTP-методу, а RouteNotFound в группе ресурсов принимает любой метод.
func auditMatchedRequests(routes map[*echo.Route]echo.MiddlewareFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			for route, startAudit := range routes {
				if route.Path == c.Path() && (route.Method == c.Request().Method || route.Method == echo.RouteNotFound) {
					return startAudit(next)(c)
				}
			}

			return next(c)
		}
	}
}
