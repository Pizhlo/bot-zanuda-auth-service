// Package decision вычисляет набор решений без изменения ресурсов и отношений.
package decision

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"auth-service/internal/model"
	"auth-service/internal/storage"
	"auth-service/pkg/audit"

	"github.com/google/uuid"
)

var (
	// ErrUnauthorized обозначает отсутствие доверенного клиента.
	ErrUnauthorized = errors.New(CodeUnauthorized)
	// ErrForbidden обозначает недопустимого клиента или scope.
	ErrForbidden = errors.New(CodeForbidden)
	// ErrSubjectMismatch обозначает несовпадение доверенной личности и тела.
	ErrSubjectMismatch = errors.New(CodeSubjectMismatch)
	// ErrUserNotFound обозначает незарегистрированного пользователя.
	ErrUserNotFound = errors.New(CodeUserNotFound)
	// ErrIdentityUnavailable обозначает недоступность хранилища личности.
	ErrIdentityUnavailable = errors.New(CodeIdentityUnavailable)
	// ErrOpenFGAUnavailable обозначает ошибку проверки отношений.
	ErrOpenFGAUnavailable = errors.New(CodeOpenFGAUnavailable)
	// ErrDecisionStoreUnavailable означает, что сервис не подтвердил запись решения.
	ErrDecisionStoreUnavailable = errors.New(CodeDecisionStoreUnavailable)
	// ErrPolicyUnavailable обозначает ошибку вычисления политики полей.
	ErrPolicyUnavailable = errors.New(CodePolicyUnavailable)
)

// Caller передаёт личность из доверенной HTTP-границы: проверенный сервисный ClientID
// и TelegramID из заголовка. Значения из тела или JWT пользователя сюда не копируются.
type Caller struct{ ClientID, TelegramID string }

//go:generate mockgen -source=decision.go -destination=mocks/decision.go -package=mocks

type decisionStore interface {
	SaveDecision(context.Context, model.DecisionRecord) error
}

type identityStore interface {
	GetUserIDByTelegramID(context.Context, string) (uuid.UUID, error)
}
type relationChecker interface {
	CheckModelAvailability(context.Context) error
	BatchCheck(context.Context, []model.RelationCheck, model.Consistency) ([]bool, error)
	CheckRelation(context.Context, string, string, string, model.Consistency) (bool, error)
	ModelID() string
}
type fieldPolicy interface {
	CheckFields(string, string, []string) ([]string, error)
	Version() string
}

// Service последовательно сверяет пользователя, проверяет отношения OpenFGA
// и, только после разрешения на update, фиксированную политику полей Casbin.
// Он не регистрирует пользователей, не меняет tuples и не кеширует решения.
type Service struct {
	decisions decisionStore
	users     identityStore
	relations relationChecker
	fields    fieldPolicy
}

// serviceOption задаёт одну зависимость или параметр сервиса перед валидацией New.
type serviceOption func(*Service)

// WithDecisionStore подключает обязательное хранилище завершённых решений.
func WithDecisionStore(store decisionStore) serviceOption {
	return func(s *Service) { s.decisions = store }
}

// WithIdentityStore подключает поиск внутреннего UUID по доверенному Telegram ID.
func WithIdentityStore(users identityStore) serviceOption {
	return func(s *Service) { s.users = users }
}

// WithRelationChecker подключает проверки на уже выбранной версии модели OpenFGA.
func WithRelationChecker(relations relationChecker) serviceOption {
	return func(s *Service) { s.relations = relations }
}

// WithFieldPolicy подключает загруженную неизменяемую политику полей.
func WithFieldPolicy(fields fieldPolicy) serviceOption {
	return func(s *Service) { s.fields = fields }
}

// New применяет опции и проверяет зависимости, версии правил.
// Модель OpenFGA и политика полей должны быть готовы до запуска HTTP.
func New(opts ...serviceOption) (*Service, error) {
	s := &Service{}
	for _, opt := range opts {
		opt(s)
	}

	if s.users == nil {
		return nil, errors.New("identity store is required")
	}

	if s.relations == nil {
		return nil, errors.New("relation checker is required")
	}

	if s.fields == nil {
		return nil, errors.New("field policy is required")
	}

	if s.decisions == nil {
		return nil, errors.New("decision store is required")
	}

	if s.relations.ModelID() == "" || s.fields.Version() == "" {
		return nil, errors.New("authorization model and field policy must be loaded")
	}

	return s, nil
}

// Check вычисляет набор решений после валидации запроса и доверенной личности.
// Ошибка зависимости возвращается отдельно от deny; дальнейшие этапы при отказе не запускаются.
// Завершённый результат получает новый DecisionID, даже при повторном RequestID.
// Сбой доставки аудита не меняет уже вычисленное решение.
func (s *Service) Check(ctx context.Context, caller Caller, req model.CheckDecisionRequest) (model.CheckDecisionResponse, error) {
	a := currentAttempt(ctx)
	if a == nil {
		return model.CheckDecisionResponse{}, audit.ErrMissingAttempt
	}

	a.id = req.RequestID
	if caller.ClientID != "" {
		a.fields[audit.KeyCaller] = caller.ClientID
	}

	resp, err := s.evaluateAndSave(ctx, caller, req, a)
	a.failure = err

	return resp, err
}

// evaluateAndSave выполняет одну попытку от валидации до записи результата. Сначала определяет
// объект и отношение по типу операции, затем сверяет subject с доверенной личностью.
// Только после этого обращается к правилам доступа. Ошибка любого этапа остаётся
// ошибкой запроса, а вычисленные allow и deny возвращаются после подтверждения БД.
func (s *Service) evaluateAndSave(ctx context.Context, caller Caller, req model.CheckDecisionRequest, a *attempt) (model.CheckDecisionResponse, error) {
	started := time.Now()

	a.at(audit.StageValidateRequest.String())

	checks, err := validateRequest(req)
	if err != nil {
		return model.CheckDecisionResponse{}, fmt.Errorf("validate decision request: %w", err)
	}

	a.operation(req.Checks)
	a.at(audit.StageVerifySubject.String())

	if err := s.verifySubject(ctx, caller, req.Subject); err != nil {
		return model.CheckDecisionResponse{}, fmt.Errorf("verify decision subject: %w", err)
	}

	a.verifiedSubject(req.Subject.ID, checks)

	if err := s.evaluate(ctx, req, checks, a); err != nil {
		return model.CheckDecisionResponse{}, fmt.Errorf("evaluate decision: %w", err)
	}

	resp := s.decisionResponse(req, checks, started)
	a.evaluated(resp)

	a.at(stageSaveDecision)

	if err := s.saveDecision(ctx, req, caller, checks, resp); err != nil {
		return model.CheckDecisionResponse{}, fmt.Errorf("persist evaluated decision: %w", err)
	}

	a.at(stageCompleted)

	return resp, nil
}

func (s *Service) decisionResponse(req model.CheckDecisionRequest, checks []model.StoredCheck, started time.Time) model.CheckDecisionResponse {
	results := make([]model.DecisionResult, len(checks))
	for i, c := range checks {
		reasons := []model.DecisionReason{}
		if req.Options.IncludeReasons {
			reasons = c.Reasons
		}

		results[i] = model.DecisionResult{CheckID: c.CheckID, Result: c.Result, Allow: c.Result == model.DecisionResultAllow, Reasons: reasons}
	}

	return model.CheckDecisionResponse{RequestID: req.RequestID, DecisionID: uuid.New(), Results: results,
		Meta: model.DecisionMeta{Subject: "user:" + req.Subject.ID.String(), PolicyVersion: s.fields.Version(), AuthorizationModelID: s.relations.ModelID(), LatencyMS: time.Since(started).Milliseconds()}}
}

func (s *Service) saveDecision(ctx context.Context, req model.CheckDecisionRequest, caller Caller, checks []model.StoredCheck, resp model.CheckDecisionResponse) error {
	record := model.DecisionRecord{DecisionID: resp.DecisionID, RequestID: req.RequestID, ClientID: caller.ClientID, SubjectID: req.Subject.ID, Checks: checks, PolicyVersion: resp.Meta.PolicyVersion, AuthorizationModelID: resp.Meta.AuthorizationModelID}
	if err := s.decisions.SaveDecision(ctx, record); err != nil {
		return fmt.Errorf("save completed decision: %w: %w", ErrDecisionStoreUnavailable, err)
	}

	return nil
}

func (s *Service) verifySubject(ctx context.Context, caller Caller, subject model.DecisionSubject) error {
	if caller.ClientID == "" {
		return ErrUnauthorized
	}

	if caller.TelegramID == "" {
		return model.InvalidDecisionRequest("X-Telegram-User-Id header is required")
	}

	if !model.ValidTelegramID(caller.TelegramID) {
		return model.InvalidDecisionRequest("X-Telegram-User-Id header must be a positive decimal int64 without spaces, signs or leading zeros")
	}

	if subject.Attributes.TelegramUserID != nil && *subject.Attributes.TelegramUserID != caller.TelegramID {
		return model.InvalidDecisionRequest("subject.attributes.telegram_user_id must match the X-Telegram-User-Id header")
	}

	id, err := s.users.GetUserIDByTelegramID(ctx, caller.TelegramID)
	if errors.Is(err, storage.ErrNotFound) {
		return ErrUserNotFound
	}

	if err != nil {
		return fmt.Errorf("%w: %w", ErrIdentityUnavailable, err)
	}

	if id == uuid.Nil {
		return ErrUserNotFound
	}

	if id != subject.ID {
		return ErrSubjectMismatch
	}

	return nil
}

// evaluate группирует основные отношения по согласованности. Проверки владельцев
// зависят от результата can_manage_members и выполняются отдельным этапом.
func (s *Service) evaluate(ctx context.Context, req model.CheckDecisionRequest, checks []model.StoredCheck, a *attempt) error {
	mode := req.ConsistencyPreference()

	subject := "user:" + req.Subject.ID.String()

	primary := make([]bool, len(checks))
	if err := s.checkPrimary(ctx, subject, checks, mode, primary); err != nil {
		return err
	}

	members := ownerRelations(checks, primary)

	owners := make([]bool, len(checks))
	if len(members) > 0 {
		a.at(stageCheckTargetOwner)

		confirmed, err := s.checkRelations(ctx, members, mode, owners)
		// Сохраняем подтверждённые ответы и при сбое следующей порции.
		for _, member := range members[:confirmed] {
			a.checks[member.index][fieldTargetIsOwner] = owners[member.index]
		}

		if err != nil {
			return err
		}
	}

	for i := range checks {
		c := &checks[i]
		if primary[i] && c.Action.Name == model.ActionNameUpdate {
			a.at(stageCheckFields)
		}

		allowed, reasons, err := s.outcome(req.Subject.ID, *c, primary[i], owners[i])
		if err != nil {
			return err
		}

		c.Reasons = reasons

		c.Result = model.DecisionResultDeny
		if allowed {
			c.Result = model.DecisionResultAllow
		}
	}

	return nil
}

// indexedRelation связывает запрос OpenFGA с позицией действия в исходном пакете.
type indexedRelation struct {
	index int
	query model.RelationCheck
}

// ownerRelations проверяет цель только после разрешения can_manage_members.
func ownerRelations(checks []model.StoredCheck, primary []bool) []indexedRelation {
	var members []indexedRelation

	for i, c := range checks {
		if primary[i] && c.Resource.Type == model.ResourceTypeMember {
			members = append(members, indexedRelation{index: i, query: model.RelationCheck{
				ID: "owner-" + strconv.Itoa(i), User: "user:" + c.Resource.ID.String(),
				Object: *c.CheckedObject, Relation: string(model.RelationTypeOwner),
			}})
		}
	}

	return members
}

// checkRelations возвращает число подтверждённых запросов в начале группы.
func (s *Service) checkRelations(ctx context.Context, group []indexedRelation, mode model.Consistency, answers []bool) (int, error) {
	const batchLimit = 50

	confirmed := 0

	for chunk := range slices.Chunk(group, batchLimit) {
		queries := make([]model.RelationCheck, len(chunk))
		for j, item := range chunk {
			queries[j] = item.query
		}

		results, err := s.queryRelations(ctx, queries, mode)
		if err != nil {
			return confirmed, fmt.Errorf("check relations: %w: %w", ErrOpenFGAUnavailable, err)
		}

		if len(results) != len(chunk) {
			return confirmed, fmt.Errorf("incomplete relationship checks: %w", ErrOpenFGAUnavailable)
		}

		for j, item := range chunk {
			answers[item.index] = results[j]
		}

		confirmed += len(chunk)
	}

	return confirmed, nil
}

// outcome применяет только ограничения, относящиеся к конкретному действию.
func (s *Service) outcome(subject uuid.UUID, c model.StoredCheck, allowed, isOwner bool) (bool, []model.DecisionReason, error) {
	if c.CheckedObject == nil {
		return true, reason(model.ReasonAllowedForRegisteredUser, fmt.Sprintf(messageRegisteredUser, subject, c.Resource.ID)), nil
	}

	object, relation := *c.CheckedObject, *c.CheckedRelation
	if relation == model.RelationHasPersonalSpace {
		if allowed {
			return false, reason(model.ReasonPersonalSpaceAlreadyExists, fmt.Sprintf(messagePersonalSpaceAlreadyExists, relation, object)), nil
		}

		return true, reason(model.ReasonFirstPersonalSpace, fmt.Sprintf(messageFirstPersonalSpace, relation, object)), nil
	}

	if !allowed {
		return false, reason(model.ReasonDeniedByFGARelation, fmt.Sprintf(messageRelationAbsent, relation, object, subject)), nil
	}

	if isOwner {
		return false, reason(model.ReasonProtectedSpaceOwner, fmt.Sprintf(messageProtectedOwner, c.Resource.ID, object)), nil
	}

	reasons := reason(model.ReasonAllowedViaFGARelation, fmt.Sprintf(messageRelationPresent, relation, object, subject))
	if c.Action.Name == model.ActionNameUpdate {
		return s.checkFields(c.DecisionCheck, reasons)
	}

	return true, reasons, nil
}

// checkFields дополняет успешную проверку объекта; одно запрещённое имя отменяет весь update.
func (s *Service) checkFields(req model.DecisionCheck, reasons []model.DecisionReason) (bool, []model.DecisionReason, error) {
	forbidden, err := s.fields.CheckFields(string(req.Resource.Type), string(req.Action.Name), req.Action.Attributes.FieldMask)
	if err != nil {
		return false, nil, fmt.Errorf("check editable fields: %w: %w", ErrPolicyUnavailable, err)
	}

	if len(forbidden) > 0 {
		return false, reason(model.ReasonForbiddenFields, fmt.Sprintf(messageForbiddenFields, req.Resource.Type, req.Action.Name, reasonFields(forbidden))), nil
	}

	return true, append(reasons, model.DecisionReason{Code: model.ReasonAllowedFields, Message: fmt.Sprintf(messageAllowedFields, req.Resource.Type, req.Action.Name, reasonFields(req.Action.Attributes.FieldMask))}), nil
}

func (s *Service) checkPrimary(ctx context.Context, subject string, checks []model.StoredCheck, mode model.Consistency, primary []bool) error {
	var usual, personal []indexedRelation

	shared := false

	for i, c := range checks {
		if c.CheckedObject == nil {
			shared = true
			continue
		}

		item := indexedRelation{index: i, query: model.RelationCheck{
			ID: "primary-" + strconv.Itoa(i), User: subject, Object: *c.CheckedObject, Relation: *c.CheckedRelation,
		}}
		if *c.CheckedRelation == model.RelationHasPersonalSpace && mode != model.HigherConsistency {
			personal = append(personal, item)
		} else {
			usual = append(usual, item)
		}
	}

	if shared {
		if err := s.relations.CheckModelAvailability(ctx); err != nil {
			return fmt.Errorf("check pinned model availability: %w: %w", ErrOpenFGAUnavailable, err)
		}
	}

	if _, err := s.checkRelations(ctx, usual, mode, primary); err != nil {
		return err
	}

	if _, err := s.checkRelations(ctx, personal, model.HigherConsistency, primary); err != nil {
		return err
	}

	return nil
}

func (s *Service) queryRelations(ctx context.Context, queries []model.RelationCheck, mode model.Consistency) ([]bool, error) {
	if len(queries) != 1 {
		return s.relations.BatchCheck(ctx, queries, mode)
	}

	q := queries[0]

	allowed, err := s.relations.CheckRelation(ctx, q.User, q.Relation, q.Object, mode)
	if err != nil {
		return nil, err
	}

	return []bool{allowed}, nil
}
