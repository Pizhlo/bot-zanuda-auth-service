package decision

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"auth-service/internal/model"
	"auth-service/internal/service/decision/mocks"
	"auth-service/internal/storage"
	"auth-service/pkg/audit"

	"github.com/golang/mock/gomock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	t.Parallel()

	override := func(opt serviceOption) func(*fixture) []serviceOption {
		return func(f *fixture) []serviceOption { return append(allDecisionOptions(f), opt) }
	}
	noMocks := func(*fixture) {}
	versions := func(f *fixture) {
		f.relations.EXPECT().ModelID().Return("pinned-model")
		f.fields.EXPECT().Version().Return("policy-version")
	}
	tests := []struct {
		name         string
		options      func(*fixture) []serviceOption
		prepareMocks func(*fixture)
		wantErr      require.ErrorAssertionFunc
		want         func(*testing.T, *Service, *fixture)
	}{
		{"ready dependencies", allDecisionOptions, versions, require.NoError, wantReadyDecisionService},
		{"no options", func(*fixture) []serviceOption { return nil }, noMocks, wantConstructorError("identity store is required"), wantNilDecisionService},
		{"missing identity store", override(WithIdentityStore(nil)), noMocks, wantConstructorError("identity store is required"), wantNilDecisionService},
		{"missing relation checker", override(WithRelationChecker(nil)), noMocks, wantConstructorError("relation checker is required"), wantNilDecisionService},
		{"missing field policy", override(WithFieldPolicy(nil)), noMocks, wantConstructorError("field policy is required"), wantNilDecisionService},
		{"missing decision store", override(WithDecisionStore(nil)), noMocks, wantConstructorError("decision store is required"), wantNilDecisionService},
		{"model not loaded", allDecisionOptions, func(f *fixture) { f.relations.EXPECT().ModelID().Return("") }, wantConstructorError("authorization model and field policy must be loaded"), wantNilDecisionService},
		{"policy not loaded", allDecisionOptions, func(f *fixture) {
			f.relations.EXPECT().ModelID().Return("pinned-model")
			f.fields.EXPECT().Version().Return("")
		}, wantConstructorError("authorization model and field policy must be loaded"), wantNilDecisionService},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newDecisionDependencies(t)
			tc.prepareMocks(f)

			got, err := New(tc.options(f)...)
			tc.wantErr(t, err)

			tc.want(t, got, f)
		})
	}
}

func allDecisionOptions(f *fixture) []serviceOption {
	return []serviceOption{WithIdentityStore(f.users), WithRelationChecker(f.relations), WithFieldPolicy(f.fields), WithDecisionStore(f.store)}
}

func wantReadyDecisionService(t *testing.T, got *Service, f *fixture) {
	t.Helper()
	require.NotNil(t, got)
	require.Same(t, f.users, got.users)
	require.Same(t, f.relations, got.relations)
	require.Same(t, f.fields, got.fields)
	require.Same(t, f.store, got.decisions)
}

func wantConstructorError(message string) require.ErrorAssertionFunc {
	return func(t require.TestingT, err error, _ ...any) { require.EqualError(t, err, message) }
}

func wantNilDecisionService(t *testing.T, got *Service, _ *fixture) {
	t.Helper()
	require.Nil(t, got)
}

type fixture struct {
	t         *testing.T
	store     *mocks.MockdecisionStore
	users     *mocks.MockidentityStore
	relations *mocks.MockrelationChecker
	fields    *mocks.MockfieldPolicy

	req    model.CheckDecisionRequest
	caller Caller
}

func newDecisionDependencies(t *testing.T) *fixture {
	t.Helper()

	ctrl := gomock.NewController(t)

	return &fixture{
		t:         t,
		store:     mocks.NewMockdecisionStore(ctrl),
		users:     mocks.NewMockidentityStore(ctrl),
		relations: mocks.NewMockrelationChecker(ctrl),
		fields:    mocks.NewMockfieldPolicy(ctrl),
	}
}

func newFixture(t *testing.T) (*fixture, *Service) {
	t.Helper()

	f := newDecisionDependencies(t)
	f.caller = Caller{ClientID: "bot", TelegramID: "42"}
	f.req = model.CheckDecisionRequest{
		RequestID: uuid.New(),
		Subject:   model.DecisionSubject{ID: uuid.New(), Type: model.ResourceTypeUser},
		Checks: []model.DecisionCheck{{CheckID: "one", Action: model.DecisionAction{
			Name:       model.ActionNameUpdate,
			Attributes: model.DecisionActionAttributes{FieldMask: []string{"text", "title"}},
		},
			Resource: model.DecisionResource{ID: uuid.New(), Type: model.ResourceTypeNote}}},
		Options: model.DecisionOptions{IncludeReasons: true},
	}
	f.relations.EXPECT().ModelID().Return("pinned-model").AnyTimes()
	f.fields.EXPECT().Version().Return("casbin:sha256:test").AnyTimes()
	svc, err := New(allDecisionOptions(f)...)
	require.NoError(t, err)

	return f, svc
}

func (f *fixture) completed() {
	f.store.EXPECT().SaveDecision(gomock.Any(), gomock.Any())
}

func (f *fixture) identity() {
	f.users.EXPECT().GetUserIDByTelegramID(gomock.Any(), "42").Return(f.req.Subject.ID, nil)
}
func (f *fixture) primary(allowed bool, err error) *gomock.Call {
	return f.relations.EXPECT().CheckRelation(gomock.Any(), "user:"+f.req.Subject.ID.String(), "can_update", "note:"+f.req.Checks[0].Resource.ID.String(), model.HigherConsistency).Return(allowed, err)
}

func TestEvaluateAndSave(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		wantAudit func(*testing.T, *attempt)
		expect    func(*fixture)
		wantErr   error
		want      func(*testing.T, model.CheckDecisionResponse)
	}{
		{name: "allow", wantAudit: wantDecisionStage(stageCompleted), want: func(t *testing.T, resp model.CheckDecisionResponse) {
			t.Helper()
			require.True(t, resp.Results[0].Allow)
			require.NotEmpty(t, resp.Results[0].Reasons)
			require.Equal(t, "allowed_via_fga_relation", resp.Results[0].Reasons[0].Code)
		}, expect: func(f *fixture) {
			f.completed()
			f.identity()
			first := f.primary(true, nil)
			f.fields.EXPECT().CheckFields("note", "update", []string{"text", "title"}).After(first).Return([]string{}, nil)
		}},
		{name: "write fails after allow", expect: expectFailedDecisionSave(true), wantErr: ErrDecisionStoreUnavailable, want: wantEvaluationFailure, wantAudit: wantSaveFailureAudit(model.DecisionResultAllow)},
		{name: "write fails after deny", expect: expectFailedDecisionSave(false), wantErr: ErrDecisionStoreUnavailable, want: wantEvaluationFailure, wantAudit: wantSaveFailureAudit(model.DecisionResultDeny)},
		{name: "subject verification failed", expect: func(f *fixture) { f.caller.ClientID = "" }, wantErr: ErrUnauthorized, want: wantEvaluationFailure, wantAudit: wantDecisionStage(audit.StageVerifySubject.String())},
		{
			name: "invalid request", wantAudit: wantDecisionStage(audit.StageValidateRequest.String()),
			wantErr: model.ErrInvalidDecisionRequest, want: wantEvaluationFailure,
			expect: func(f *fixture) { f.req.RequestID = uuid.Nil },
		},
		{
			name: "fga unavailable", wantAudit: wantDecisionStage(stageCheckRelation),
			wantErr: ErrOpenFGAUnavailable, want: wantEvaluationFailure,
			expect: func(f *fixture) {
				f.identity()
				f.primary(false, context.DeadlineExceeded)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tt.expect(f)

			a := &attempt{fields: audit.EventContext{}}
			resp, err := svc.evaluateAndSave(t.Context(), f.caller, f.req, a)
			require.ErrorIs(t, err, tt.wantErr)

			tt.want(t, resp)

			tt.wantAudit(t, a)
		})
	}
}

func TestVerifySubject(t *testing.T) {
	t.Parallel()

	const invalidHeader = "X-Telegram-User-Id header must be a positive decimal int64 without spaces, signs or leading zeros"

	noAdditionalChecks := func(*testing.T, error) {}
	tests := []struct {
		name    string
		expect  func(*fixture)
		wantErr error
		want    func(*testing.T, error)
	}{
		{name: "missing client", want: noAdditionalChecks, wantErr: ErrUnauthorized, expect: func(f *fixture) { f.caller.ClientID = "" }},
		{
			name: "negative ID",
			want: wantDecisionHeaderError(invalidHeader), wantErr: model.ErrInvalidDecisionRequest,
			expect: func(f *fixture) { f.caller.TelegramID = "-42" },
		},
		{
			name: "telegram mismatch",
			want: noAdditionalChecks, wantErr: model.ErrInvalidDecisionRequest,
			expect: func(f *fixture) {
				value := "43"
				f.req.Subject.Attributes.TelegramUserID = &value
			},
		},
		{
			name: "subject mismatch",
			want: noAdditionalChecks, wantErr: ErrSubjectMismatch,
			expect: func(f *fixture) { f.users.EXPECT().GetUserIDByTelegramID(gomock.Any(), "42").Return(uuid.New(), nil) },
		},
		{name: "unregistered", want: noAdditionalChecks, wantErr: ErrUserNotFound, expect: func(f *fixture) {
			f.users.EXPECT().GetUserIDByTelegramID(gomock.Any(), "42").Return(uuid.Nil, storage.ErrNotFound)
		}},
		{
			name: "nil identity",
			want: noAdditionalChecks, wantErr: ErrUserNotFound,
			expect: func(f *fixture) { f.users.EXPECT().GetUserIDByTelegramID(gomock.Any(), "42").Return(uuid.Nil, nil) },
		},
		{name: "database unavailable", want: noAdditionalChecks, wantErr: ErrIdentityUnavailable, expect: func(f *fixture) {
			f.users.EXPECT().GetUserIDByTelegramID(gomock.Any(), "42").Return(uuid.Nil, errors.New("db secret must stay internal"))
		}},
		{name: "verified", want: noAdditionalChecks, expect: func(f *fixture) { f.identity() }},
		{name: "unexpanded variable", expect: func(f *fixture) { f.caller.TelegramID = "{{telegram_user_id}}" }, wantErr: model.ErrInvalidDecisionRequest, want: wantDecisionHeaderError(invalidHeader)},
		{name: "overflow", expect: func(f *fixture) { f.caller.TelegramID = "9223372036854775808" }, wantErr: model.ErrInvalidDecisionRequest, want: wantDecisionHeaderError(invalidHeader)},
		{name: "missing header", want: wantDecisionHeaderError("X-Telegram-User-Id header is required"), wantErr: model.ErrInvalidDecisionRequest, expect: func(f *fixture) { f.caller.TelegramID = "" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tt.expect(f)

			err := svc.verifySubject(t.Context(), f.caller, f.req.Subject)
			require.ErrorIs(t, err, tt.wantErr)
			tt.want(t, err)
		})
	}
}

func TestEvaluate(t *testing.T) {
	t.Parallel()

	space := uuid.New()
	parent := "space:" + space.String()

	noAdditionalChecks := func(*testing.T, *fixture, []model.DecisionReason) {}
	tests := []struct {
		name   string
		want   func(*testing.T, *fixture, []model.DecisionReason)
		expect func(*fixture)
		allow  bool
		codes  []string
		cause  error
		stage  string
	}{
		{name: "parent relation present", allow: true, codes: []string{model.ReasonAllowedViaFGARelation}, expect: expectParentRelation(space, true), want: wantParentRelation(parent, "allowed")},
		{name: "parent relation absent", codes: []string{model.ReasonDeniedByFGARelation}, expect: expectParentRelation(space, false), want: wantParentRelation(parent, "denied")},
		{name: "relation deny", want: noAdditionalChecks, codes: []string{"denied_by_fga_relation"}, expect: func(f *fixture) { f.primary(false, nil) }},
		{name: "primary relation unavailable", codes: []string{}, cause: ErrOpenFGAUnavailable, want: noAdditionalChecks, expect: func(f *fixture) { f.primary(false, context.DeadlineExceeded) }},
		{name: "update delegates to field policy", allow: true, stage: stageCheckFields, codes: []string{model.ReasonAllowedViaFGARelation, model.ReasonAllowedFields}, want: noAdditionalChecks, expect: func(f *fixture) {
			first := f.primary(true, nil)
			f.fields.EXPECT().CheckFields("note", "update", f.req.Checks[0].Action.Attributes.FieldMask).After(first).Return(nil, nil)
		}},
		{name: "membership delegates to owner check", allow: true, stage: stageCheckTargetOwner, codes: []string{model.ReasonAllowedViaFGARelation}, want: noAdditionalChecks, expect: expectMembershipEvaluation},
		{name: "shared space create", want: noAdditionalChecks, allow: true, codes: []string{"allowed_for_registered_user"}, expect: func(f *fixture) {
			f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameCreate}
			f.req.Checks[0].Resource.Type = model.ResourceTypeSpace
			f.req.Checks[0].Resource.Attributes.SpaceType = new(model.SpaceKindShared)
			f.relations.EXPECT().CheckModelAvailability(gomock.Any()).Return(nil)
		}},
		{name: "personal space create", want: noAdditionalChecks, codes: []string{model.ReasonPersonalSpaceAlreadyExists}, expect: expectExistingPersonalSpace},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tt.expect(f)
			allowed, reasons, stage, err := evaluateOne(t, svc, f.req)
			require.ErrorIs(t, err, tt.cause)
			require.Equal(t, tt.allow, allowed)
			require.Equal(t, tt.stage, stage)

			codes := make([]string, len(reasons))
			for i, r := range reasons {
				codes[i] = r.Code
			}

			require.Equal(t, tt.codes, codes)
			tt.want(t, f, reasons)
		})
	}
}

func evaluateOne(t *testing.T, svc *Service, req model.CheckDecisionRequest) (bool, []model.DecisionReason, string, error) {
	t.Helper()

	checks, err := validateRequest(req)
	require.NoError(t, err)

	attempt := &attempt{fields: audit.EventContext{}}
	attempt.operation(req.Checks)
	err = svc.evaluate(t.Context(), req, checks, attempt)

	return checks[0].Result == model.DecisionResultAllow, checks[0].Reasons, attempt.stage, err
}

func TestCheckSharedSpace(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		prepareMocks func(*fixture)
		wantErr      require.ErrorAssertionFunc
		want         func(*testing.T, model.CheckDecisionRequest, bool, []model.DecisionReason)
	}{
		{"pinned model available", func(f *fixture) { f.relations.EXPECT().CheckModelAvailability(gomock.Any()).Return(nil) }, require.NoError, func(t *testing.T, req model.CheckDecisionRequest, allowed bool, reasons []model.DecisionReason) {
			t.Helper()
			require.True(t, allowed)
			require.Equal(t, []model.DecisionReason{{Code: model.ReasonAllowedForRegisteredUser, Message: "Registered user:" + req.Subject.ID.String() + " may create shared space:" + req.Checks[0].Resource.ID.String()}}, reasons)
		}},
		{"pinned model unavailable", func(f *fixture) {
			f.relations.EXPECT().CheckModelAvailability(gomock.Any()).Return(context.DeadlineExceeded)
		}, wantUnavailableRelation, func(t *testing.T, _ model.CheckDecisionRequest, allowed bool, reasons []model.DecisionReason) {
			t.Helper()
			require.False(t, allowed)
			require.Empty(t, reasons)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tc.prepareMocks(f)
			req := f.req
			req.Checks[0] = model.DecisionCheck{CheckID: "one",
				Action:   model.DecisionAction{Name: model.ActionNameCreate},
				Resource: model.DecisionResource{Type: model.ResourceTypeSpace, ID: uuid.New(), Attributes: model.DecisionResourceAttributes{SpaceType: new(model.SpaceKindShared)}},
			}

			allowed, reasons, _, err := evaluateOne(t, svc, req)
			tc.wantErr(t, err)

			tc.want(t, req, allowed, reasons)
		})
	}
}

func wantUnavailableRelation(t require.TestingT, err error, _ ...any) {
	require.ErrorIs(t, err, ErrOpenFGAUnavailable)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

// TestCheckPersonalSpace проверяет оба состояния владельца и ошибку чтения OpenFGA.
func TestCheckPersonalSpace(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	owner := "user:" + id.String()

	expectMarker := func(exists bool, err error) func(*fixture) {
		return func(f *fixture) {
			f.relations.EXPECT().CheckRelation(gomock.Any(), owner, model.RelationHasPersonalSpace, owner, model.HigherConsistency).Return(exists, err)
		}
	}

	wantDecision := func(allowed bool, code string) func(*testing.T, bool, []model.DecisionReason) {
		return func(t *testing.T, got bool, reasons []model.DecisionReason) {
			t.Helper()
			require.Equal(t, allowed, got)
			require.Len(t, reasons, 1)
			require.Equal(t, code, reasons[0].Code)
			require.Contains(t, reasons[0].Message, owner)
			require.Contains(t, reasons[0].Message, model.RelationHasPersonalSpace)
		}
	}

	for _, tc := range []struct {
		name         string
		prepareMocks func(*fixture)
		wantErr      require.ErrorAssertionFunc
		want         func(*testing.T, bool, []model.DecisionReason)
	}{
		{name: "first", prepareMocks: expectMarker(false, nil), wantErr: require.NoError, want: wantDecision(true, model.ReasonFirstPersonalSpace)},
		{name: "already exists", prepareMocks: expectMarker(true, nil), wantErr: require.NoError, want: wantDecision(false, model.ReasonPersonalSpaceAlreadyExists)},
		{
			name:         "unavailable",
			prepareMocks: expectMarker(false, context.DeadlineExceeded),
			wantErr:      wantUnavailableRelation,
			want: func(t *testing.T, allowed bool, reasons []model.DecisionReason) {
				t.Helper()
				require.False(t, allowed)
				require.Empty(t, reasons)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tc.prepareMocks(f)

			f.req.Subject.ID = id
			f.req.Options.Consistency = new(model.MinimizeLatency)
			f.req.Checks[0] = model.DecisionCheck{CheckID: "one", Action: model.DecisionAction{Name: model.ActionNameCreate}, Resource: model.DecisionResource{ID: uuid.New(), Type: model.ResourceTypeSpace, Attributes: model.DecisionResourceAttributes{SpaceType: new(model.SpaceKindPersonal)}}}
			allowed, reasons, _, err := evaluateOne(t, svc, f.req)
			tc.wantErr(t, err)

			tc.want(t, allowed, reasons)
		})
	}
}

func TestServiceQueryRelations(t *testing.T) {
	t.Parallel()

	const mode = model.MinimizeLatency

	single := model.RelationCheck{ID: "owner-2", User: "user:target", Object: "space:s", Relation: "owner"}
	batch := []model.RelationCheck{single, {ID: "owner-3", User: "user:other", Object: "space:s", Relation: "owner"}}
	expectSingle := func(err error) func(*fixture) {
		return func(f *fixture) {
			f.relations.EXPECT().CheckRelation(gomock.Any(), single.User, single.Relation, single.Object, mode).Return(false, err)
		}
	}

	expectBatch := func(result []bool, err error) func(*fixture) {
		return func(f *fixture) { f.relations.EXPECT().BatchCheck(gomock.Any(), batch, mode).Return(result, err) }
	}
	for _, tc := range []struct {
		name    string
		queries []model.RelationCheck
		expect  func(*fixture)
		want    []bool
		err     error
	}{
		{"single deny", batch[:1], expectSingle(nil), []bool{false}, nil},
		{"single unavailable", batch[:1], expectSingle(context.DeadlineExceeded), nil, context.DeadlineExceeded},
		{"batch", batch, expectBatch([]bool{true, false}, nil), []bool{true, false}, nil},
		{"batch unavailable", batch, expectBatch(nil, context.Canceled), nil, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tc.expect(f)

			got, err := svc.queryRelations(t.Context(), tc.queries, mode)
			require.ErrorIs(t, err, tc.err)

			require.Equal(t, tc.want, got)
		})
	}
}

func TestServiceCheckRelations(t *testing.T) {
	t.Parallel()

	group := make([]indexedRelation, 51)

	queries := make([]model.RelationCheck, len(group))
	for i := range group {
		queries[i] = model.RelationCheck{ID: "primary-" + strconv.Itoa(50-i), Object: "note:" + strconv.Itoa(i), Relation: "can_view", User: "user:u"}
		group[i] = indexedRelation{index: 50 - i, query: queries[i]}
	}

	const mode = model.HigherConsistency

	first := make([]bool, 50)
	first[0], first[49] = true, true
	prefix := make([]bool, 51)
	prefix[1], prefix[50] = true, true
	full := append([]bool(nil), prefix...)
	full[0] = true

	expectChunks := func(failure error) func(*fixture) {
		return func(f *fixture) {
			call := f.relations.EXPECT().BatchCheck(gomock.Any(), queries[:50], mode).Return(first, nil)
			f.relations.EXPECT().CheckRelation(gomock.Any(), "user:u", "can_view", "note:50", mode).After(call).Return(true, failure)
		}
	}
	for _, tc := range []struct {
		name    string
		group   []indexedRelation
		expect  func(*fixture)
		count   int
		want    []bool
		wantErr require.ErrorAssertionFunc
	}{
		{"empty", nil, func(*fixture) {}, 0, make([]bool, 51), require.NoError},
		{"scatter by index", group, expectChunks(nil), 51, full, require.NoError},
		{"confirmed prefix", group, expectChunks(context.DeadlineExceeded), 50, prefix, wantUnavailableRelation},
		{"incomplete", group, func(f *fixture) {
			f.relations.EXPECT().BatchCheck(gomock.Any(), queries[:50], mode).Return(first[:49], nil)
		}, 0, make([]bool, 51), func(t require.TestingT, err error, _ ...any) {
			require.ErrorIs(t, err, ErrOpenFGAUnavailable)
			require.ErrorContains(t, err, "incomplete relationship checks")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tc.expect(f)

			answers := make([]bool, len(group))

			n, err := svc.checkRelations(t.Context(), tc.group, mode, answers)
			tc.wantErr(t, err)

			require.Equal(t, tc.count, n)
			require.Equal(t, tc.want, answers)
		})
	}
}

func TestServiceCheckPrimary(t *testing.T) {
	t.Parallel()

	const user = "user:u"

	items := []model.StoredCheck{
		{CheckedObject: new(user), CheckedRelation: new(model.RelationHasPersonalSpace)},
		{},
		{CheckedObject: new("note:n"), CheckedRelation: new("can_view")},
	}
	queries := []model.RelationCheck{
		{ID: "primary-0", User: user, Object: user, Relation: model.RelationHasPersonalSpace},
		{ID: "primary-2", User: user, Object: "note:n", Relation: "can_view"},
	}
	available := func(f *fixture) *gomock.Call {
		return f.relations.EXPECT().CheckModelAvailability(gomock.Any()).Return(nil)
	}
	usual := func(f *fixture, err error) *gomock.Call {
		return f.relations.EXPECT().CheckRelation(gomock.Any(), user, "can_view", "note:n", model.MinimizeLatency).After(available(f)).Return(true, err)
	}

	split := func(err error) func(*fixture) {
		return func(f *fixture) {
			f.relations.EXPECT().CheckRelation(gomock.Any(), user, model.RelationHasPersonalSpace, user, model.HigherConsistency).After(usual(f, nil)).Return(true, err)
		}
	}
	for _, tc := range []struct {
		name    string
		mode    model.Consistency
		expect  func(*fixture)
		want    []bool
		wantErr require.ErrorAssertionFunc
	}{
		{"combined", model.HigherConsistency, func(f *fixture) {
			f.relations.EXPECT().BatchCheck(gomock.Any(), queries, model.HigherConsistency).After(available(f)).Return([]bool{true, false}, nil)
		}, []bool{true, false, false}, require.NoError},
		{"forced personal consistency", model.MinimizeLatency, split(nil), []bool{true, false, true}, require.NoError},
		{"model unavailable", model.MinimizeLatency, func(f *fixture) {
			f.relations.EXPECT().CheckModelAvailability(gomock.Any()).Return(context.DeadlineExceeded)
		}, make([]bool, 3), wantUnavailableRelation},
		{"usual failure stops personal", model.MinimizeLatency, func(f *fixture) { usual(f, context.DeadlineExceeded) }, make([]bool, 3), wantUnavailableRelation},
		{"personal unavailable", model.MinimizeLatency, split(context.DeadlineExceeded), []bool{false, false, true}, wantUnavailableRelation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tc.expect(f)

			got := make([]bool, len(items))

			err := svc.checkPrimary(t.Context(), user, items, tc.mode, got)
			tc.wantErr(t, err)

			require.Equal(t, tc.want, got)
		})
	}
}

func TestServiceOutcome(t *testing.T) {
	t.Parallel()

	user := uuid.New()
	object := "space:" + uuid.NewString()
	member := model.StoredCheck{
		DecisionCheck: model.DecisionCheck{Resource: model.DecisionResource{ID: uuid.New(), Type: model.ResourceTypeMember}},
		CheckedObject: &object, CheckedRelation: new("can_manage_members"),
	}
	personal := model.StoredCheck{CheckedObject: new("user:" + user.String()), CheckedRelation: new(model.RelationHasPersonalSpace)}
	shared := model.StoredCheck{DecisionCheck: model.DecisionCheck{Resource: model.DecisionResource{ID: uuid.New(), Type: model.ResourceTypeSpace}}}
	update := model.StoredCheck{DecisionCheck: decisionFixture().Checks[0], CheckedObject: new("note:n"), CheckedRelation: new("can_update")}

	noCalls := func(*fixture) {}
	for _, tc := range []struct {
		name           string
		check          model.StoredCheck
		primary, owner bool
		expect         func(*fixture)
		want           bool
		err            error
		reasons        func(*testing.T, []model.DecisionReason)
	}{
		{"protected owner", member, true, true, noCalls, false, nil, wantOwnerReason(object, model.ReasonProtectedSpaceOwner)},
		{"other member", member, true, false, noCalls, true, nil, wantOwnerReason(object, model.ReasonAllowedViaFGARelation)},
		{"no permission", member, false, false, noCalls, false, nil, wantOwnerReason(object, model.ReasonDeniedByFGARelation)},
		{"first personal", personal, false, false, noCalls, true, nil, wantOwnerReason(*personal.CheckedObject, model.ReasonFirstPersonalSpace)},
		{"existing personal", personal, true, false, noCalls, false, nil, wantOwnerReason(*personal.CheckedObject, model.ReasonPersonalSpaceAlreadyExists)},
		{"shared", shared, false, false, noCalls, true, nil, wantOwnerReason(shared.Resource.ID.String(), model.ReasonAllowedForRegisteredUser)},
		{"policy unavailable", update, true, false, func(f *fixture) {
			f.fields.EXPECT().CheckFields("note", "update", update.Action.Attributes.FieldMask).Return(nil, context.DeadlineExceeded)
		}, false, ErrPolicyUnavailable, func(t *testing.T, r []model.DecisionReason) { t.Helper(); require.Empty(t, r) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			tc.expect(f)

			allowed, reasons, err := svc.outcome(user, tc.check, tc.primary, tc.owner)
			require.ErrorIs(t, err, tc.err)

			require.Equal(t, tc.want, allowed)
			tc.reasons(t, reasons)
		})
	}
}

// TestEvaluate_OwnerAudit сохраняет только сведения из завершённых порций owner.
func TestEvaluate_OwnerAudit(t *testing.T) {
	t.Parallel()

	f, svc := newFixture(t)

	const count = 51

	const mode = model.HigherConsistency

	space := uuid.New()
	f.req.Checks = make([]model.DecisionCheck, count)
	owners := make([]model.RelationCheck, count)
	allowed := make([]bool, 50)

	for i := range f.req.Checks {
		id := strconv.Itoa(i)
		target := uuid.New()
		f.req.Checks[i] = model.DecisionCheck{CheckID: "primary-" + id, Action: model.DecisionAction{Name: model.ActionNameRemove}, Resource: model.DecisionResource{
			ID: target, Type: model.ResourceTypeMember, Attributes: model.DecisionResourceAttributes{SpaceID: &space},
		}}

		owners[i] = model.RelationCheck{ID: "owner-" + id, User: "user:" + target.String(), Object: "space:" + space.String(), Relation: "owner"}
		if i < len(allowed) {
			allowed[i] = true
		}
	}

	checks, err := validateRequest(f.req)
	require.NoError(t, err)

	a := &attempt{fields: audit.EventContext{}}
	a.operation(f.req.Checks)

	firstOwners := make([]bool, 50)
	firstOwners[0] = true
	gomock.InOrder(
		f.relations.EXPECT().BatchCheck(gomock.Any(), gomock.Len(50), mode).Return(allowed, nil),
		f.relations.EXPECT().CheckRelation(gomock.Any(), "user:"+f.req.Subject.ID.String(), "can_manage_members", "space:"+space.String(), mode).Return(true, nil),
		f.relations.EXPECT().BatchCheck(gomock.Any(), owners[:50], mode).Return(firstOwners, nil),
		f.relations.EXPECT().CheckRelation(gomock.Any(), owners[50].User, "owner", owners[50].Object, mode).Return(false, context.DeadlineExceeded),
	)

	err = svc.evaluate(t.Context(), f.req, checks, a)
	wantUnavailableRelation(t, err)

	require.Equal(t, stageCheckTargetOwner, a.stage)

	for i, owner := range firstOwners {
		require.Equal(t, owner, a.checks[i][fieldTargetIsOwner])
	}

	require.NotContains(t, a.checks[50], fieldTargetIsOwner)

	for _, check := range checks {
		require.Empty(t, check.Result)
		require.Empty(t, check.Reasons)
	}
}

func newTestAuditor(t *testing.T, publisher *auditPublisher) audit.Source {
	t.Helper()

	sender, err := audit.NewSender(audit.WithClient(publisher), audit.WithTopic("test"))
	require.NoError(t, err)

	return audit.NewAuditor(audit.WithSender(sender), audit.WithDeliveryTimeout(time.Second))
}

func auditedCheck(t *testing.T, svc *Service, source audit.Source, f *fixture) (resp model.CheckDecisionResponse, err error) {
	t.Helper()

	err = AuditRequest(t.Context(), source, OperationCheckDecision, uuid.Nil, func(ctx context.Context) error {
		resp, err = svc.Check(ctx, f.caller, f.req)
		return err
	})

	return resp, err
}

type auditPublisher struct {
	err        error
	data       []string
	bounded    bool
	contextErr error
}

func (p *auditPublisher) Publish(ctx context.Context, _ string, data []byte) error {
	p.data = append(p.data, string(data))
	_, p.bounded = ctx.Deadline()
	p.contextErr = ctx.Err()

	return p.err
}

func TestWithDecisionStore(t *testing.T) {
	t.Parallel()

	dep := mocks.NewMockdecisionStore(gomock.NewController(t))

	var s Service

	WithDecisionStore(dep)(&s)

	require.Same(t, dep, s.decisions)
}

func TestWithIdentityStore(t *testing.T) {
	t.Parallel()

	dep := mocks.NewMockidentityStore(gomock.NewController(t))

	var s Service

	WithIdentityStore(dep)(&s)

	require.Same(t, dep, s.users)
}

func TestWithRelationChecker(t *testing.T) {
	t.Parallel()

	dep := mocks.NewMockrelationChecker(gomock.NewController(t))

	var s Service

	WithRelationChecker(dep)(&s)

	require.Same(t, dep, s.relations)
}

func TestWithFieldPolicy(t *testing.T) {
	t.Parallel()

	dep := mocks.NewMockfieldPolicy(gomock.NewController(t))

	var s Service

	WithFieldPolicy(dep)(&s)

	require.Same(t, dep, s.fields)
}

func TestDecisionResponse(t *testing.T) {
	t.Parallel()

	f, s := newFixture(t)
	reasons := reason("sample", "details")

	resp := s.decisionResponse(f.req, []model.StoredCheck{{DecisionCheck: f.req.Checks[0], Result: "deny", Reasons: reasons}}, time.Now())

	require.Equal(t, "deny", resp.Results[0].Result)
	require.False(t, resp.Results[0].Allow)
	require.Equal(t, reasons, resp.Results[0].Reasons)
	require.Equal(t, f.req.RequestID, resp.RequestID)
	require.NotEqual(t, uuid.Nil, resp.DecisionID)
	require.Equal(t, "user:"+f.req.Subject.ID.String(), resp.Meta.Subject)
	require.Equal(t, "pinned-model", resp.Meta.AuthorizationModelID)
	require.GreaterOrEqual(t, resp.Meta.LatencyMS, int64(0))
}

func TestSaveDecision(t *testing.T) {
	t.Parallel()

	f, s := newFixture(t)
	resp := model.CheckDecisionResponse{DecisionID: uuid.New()}
	checks := []model.StoredCheck{{DecisionCheck: f.req.Checks[0], Result: "deny", Reasons: reason("absent", "missing relation"), CheckedObject: new("note:" + f.req.Checks[0].Resource.ID.String()), CheckedRelation: new("can_update")}}
	want := model.DecisionRecord{DecisionID: resp.DecisionID, RequestID: f.req.RequestID, ClientID: f.caller.ClientID, SubjectID: f.req.Subject.ID, Checks: checks}
	f.store.EXPECT().SaveDecision(gomock.Any(), want).Return(context.DeadlineExceeded)

	err := s.saveDecision(t.Context(), f.req, f.caller, checks, resp)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, err, ErrDecisionStoreUnavailable)
}

func TestCheckFields(t *testing.T) {
	t.Parallel()

	req := decisionFixture()

	check := func(forbidden []string, err error) func(*mocks.MockfieldPolicy) {
		return func(fields *mocks.MockfieldPolicy) {
			fields.EXPECT().CheckFields("note", "update", req.Checks[0].Action.Attributes.FieldMask).Return(forbidden, err)
		}
	}

	beforeFields := model.DecisionReason{Code: "passed", Message: "allowed relation"}

	tests := []struct {
		name        string
		expect      func(*mocks.MockfieldPolicy)
		wantErr     require.ErrorAssertionFunc
		wantAllowed bool
		wantReasons []model.DecisionReason
	}{
		{
			name: "allowed", expect: check(nil, nil), wantErr: require.NoError, wantAllowed: true,
			wantReasons: []model.DecisionReason{beforeFields, {Code: model.ReasonAllowedFields, Message: "Allowed fields for note:update: text, title"}},
		},
		{
			name: "denied", expect: check([]string{"timestamp", "created_at"}, nil), wantErr: require.NoError,
			wantReasons: []model.DecisionReason{{Code: model.ReasonForbiddenFields, Message: "Forbidden fields for note:update: created_at, timestamp"}},
		},
		{
			name: "policy unavailable", expect: check(nil, context.DeadlineExceeded),
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.ErrorIs(t, err, ErrPolicyUnavailable)
				require.ErrorIs(t, err, context.DeadlineExceeded)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fields := mocks.NewMockfieldPolicy(gomock.NewController(t))
			tt.expect(fields)
			s := Service{fields: fields}

			allowed, reasons, err := s.checkFields(req.Checks[0], []model.DecisionReason{beforeFields})
			tt.wantErr(t, err)

			require.Equal(t, tt.wantAllowed, allowed)
			require.Equal(t, tt.wantReasons, reasons)
		})
	}
}

type checkResult func(*testing.T, *fixture, []checkCall, []model.DecisionRecord, *auditPublisher)

type checkCall struct {
	response model.CheckDecisionResponse
	err      error
}

func TestCheck(t *testing.T) {
	t.Parallel()

	const timestamp = "2030-01-01T00:00:00Z"

	expectNoCalls := func(*fixture, *[]model.DecisionRecord) {}

	for _, tc := range []struct {
		name        string
		calls       int
		deliveryErr error
		check       func(*testing.T, *Service, audit.Source, *fixture) (model.CheckDecisionResponse, error)
		expect      func(*fixture, *[]model.DecisionRecord)
		want        checkResult
	}{
		{name: "no audit", calls: 1, expect: expectNoCalls, check: func(t *testing.T, s *Service, _ audit.Source, f *fixture) (model.CheckDecisionResponse, error) {
			t.Helper()
			return s.Check(t.Context(), f.caller, f.req)
		}, want: wantCheckError(audit.ErrMissingAttempt)},
		{name: "context reused after audit finished", calls: 1, expect: expectNoCalls, check: checkAfterAuditFinished, want: wantCheckError(audit.ErrMissingAttempt)},
		{name: "event for a different operation", calls: 1, expect: expectNoCalls, check: func(t *testing.T, s *Service, _ audit.Source, f *fixture) (model.CheckDecisionResponse, error) {
			t.Helper()
			ctx := context.WithValue(t.Context(), attemptKey{}, &attempt{operationName: "other"})

			return s.Check(ctx, f.caller, f.req)
		}, want: wantCheckError(audit.ErrMissingAttempt)},
		{name: "validation failure is audited", calls: 1, check: auditedCheck, expect: func(f *fixture, _ *[]model.DecisionRecord) { f.req.Subject.ID = uuid.Nil }, want: wantAuditedValidationFailure},
		{name: "shared create with unavailable model", calls: 1, check: auditedCheck, expect: expectSharedModelUnavailable, want: wantCheckError(ErrOpenFGAUnavailable)},
		{name: "shared audit", calls: 1, check: auditedCheck, expect: expectSharedDecision, want: wantCheckMetadata(timestamp, true, wantSharedAudit)},
		{name: "personal audit", calls: 1, check: auditedCheck, expect: expectPersonalDecision, want: wantCheckMetadata(timestamp, false, wantPersonalAudit)},
		{name: "member audit", calls: 1, check: auditedCheck, expect: expectMemberDecision, want: wantCheckMetadata(timestamp, true, wantMemberAudit)},
		{name: "relation and allowed fields explained", calls: 1, check: auditedCheck, expect: expectAllowedUpdate, want: wantAllowedReasons},
		{name: "repeat after access change with failed audit delivery", calls: 2, deliveryErr: errors.New("rabbit unavailable"), check: auditedCheck,
			expect: expectAccessChange, want: wantRepeatedDecisions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f, svc := newFixture(t)
			f.req.Context = model.DecisionContext{Client: "untrusted", Service: "untrusted", Time: new(timestamp)}

			var records []model.DecisionRecord
			tc.expect(f, &records)

			publisher := &auditPublisher{err: tc.deliveryErr}
			source := newTestAuditor(t, publisher)

			calls := make([]checkCall, tc.calls)
			for i := range calls {
				calls[i].response, calls[i].err = tc.check(t, svc, source, f)
			}

			tc.want(t, f, calls, records, publisher)
		})
	}
}

func checkAfterAuditFinished(t *testing.T, s *Service, source audit.Source, f *fixture) (model.CheckDecisionResponse, error) {
	t.Helper()

	var saved context.Context

	require.NoError(t, AuditRequest(t.Context(), source, OperationCheckDecision, uuid.Nil, func(ctx context.Context) error {
		saved = ctx
		return nil
	}))

	return s.Check(saved, f.caller, f.req)
}

func (f *fixture) captureRecords(records *[]model.DecisionRecord, count int) {
	f.store.EXPECT().SaveDecision(gomock.Any(), gomock.Any()).Do(func(_ context.Context, record model.DecisionRecord) { *records = append(*records, record) }).Times(count)
}

func checkTrustedDecisionFields(t *testing.T, data string, resp model.CheckDecisionResponse, timestamp string) map[string]any {
	t.Helper()

	var event map[string]any
	require.NoError(t, json.Unmarshal([]byte(data), &event))

	fields, ok := event["context"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "bot", fields["caller"])
	require.Equal(t, resp.Meta.Subject, fields["subject"])
	require.Equal(t, float64(1), fields["checks_count"])
	require.Equal(t, resp.Meta.PolicyVersion, fields["policy_version"])
	require.Equal(t, resp.Meta.AuthorizationModelID, fields["authorization_model_id"])
	require.Equal(t, resp.RequestID.String(), event["request_id"])
	require.NotEqual(t, timestamp, fields["timestamp"])
	require.NotContains(t, data, "untrusted")

	items := fields["checks"].([]any)
	require.Len(t, items, 1)
	item := items[0].(map[string]any)
	require.Equal(t, resp.Results[0].CheckID, item["check_id"])
	require.Equal(t, resp.Results[0].Result, item["decision"])

	return item
}

func wantSavedSpaceType(t *testing.T, req model.CheckDecisionRequest, saved model.DecisionRecord, fields map[string]any) {
	t.Helper()

	require.Equal(t, req.Checks[0].Resource.Attributes.SpaceType, saved.Checks[0].Resource.Attributes.SpaceType)
	require.Equal(t, string(*req.Checks[0].Resource.Attributes.SpaceType), fields["space_type"])
}

func wantSharedAudit(t *testing.T, req model.CheckDecisionRequest, saved model.DecisionRecord, fields map[string]any) {
	t.Helper()

	wantSavedSpaceType(t, req, saved, fields)
	require.Nil(t, saved.Checks[0].CheckedObject)
	require.Nil(t, saved.Checks[0].CheckedRelation)
	require.Nil(t, fields["checked_object"])
	require.Nil(t, fields["checked_relation"])
}

func wantPersonalAudit(t *testing.T, req model.CheckDecisionRequest, saved model.DecisionRecord, fields map[string]any) {
	t.Helper()

	wantSavedSpaceType(t, req, saved, fields)
	owner := "user:" + req.Subject.ID.String()
	require.Equal(t, &owner, saved.Checks[0].CheckedObject)
	require.Equal(t, new(model.RelationHasPersonalSpace), saved.Checks[0].CheckedRelation)
	require.Equal(t, owner, fields["checked_object"])
	require.Equal(t, model.RelationHasPersonalSpace, fields["checked_relation"])
}

func wantMemberAudit(t *testing.T, req model.CheckDecisionRequest, saved model.DecisionRecord, fields map[string]any) {
	t.Helper()

	object := "space:" + req.Checks[0].Resource.Attributes.SpaceID.String()
	relation := "can_manage_members"

	require.Equal(t, &object, saved.Checks[0].CheckedObject)
	require.Equal(t, &relation, saved.Checks[0].CheckedRelation)
	require.Equal(t, object, fields["checked_object"])
	require.Equal(t, relation, fields["checked_relation"])
	require.Equal(t, req.Checks[0].Resource.ID.String(), fields["target_user_id"])
	require.Equal(t, "admin", fields["role"])
}

func wantRepeatedDecisions(t *testing.T, f *fixture, calls []checkCall, saved []model.DecisionRecord, pub *auditPublisher) {
	t.Helper()

	first := calls[0].response
	require.NoError(t, calls[0].err)
	require.True(t, first.Results[0].Allow)
	require.Empty(t, first.Results[0].Reasons)
	require.NotNil(t, first.Results[0].Reasons)

	second := calls[1].response
	require.NoError(t, calls[1].err)
	require.False(t, second.Results[0].Allow)
	require.NotEqual(t, first.DecisionID, second.DecisionID)
	require.Len(t, saved, 2)

	for i, resp := range []model.CheckDecisionResponse{first, second} {
		require.Equal(t, resp.DecisionID, saved[i].DecisionID)
		require.Equal(t, f.req.RequestID, saved[i].RequestID)
		require.Equal(t, resp.Results[0].Result, saved[i].Checks[0].Result)
		require.NotEmpty(t, saved[i].Checks[0].Reasons)
		require.Equal(t, f.req.Checks[0].Action, saved[i].Checks[0].Action)
		require.Equal(t, f.req.Checks[0].Resource, saved[i].Checks[0].Resource)
	}

	require.Len(t, pub.data, 2)
	require.True(t, pub.bounded)
	require.Contains(t, pub.data[0], first.DecisionID.String())
	require.Contains(t, pub.data[0], `"caller":"bot"`)
	require.Contains(t, pub.data[0], `"checked_relation":"can_update"`)
	require.Contains(t, pub.data[0], `"subject":"user:`+f.req.Subject.ID.String()+`"`)
}

func wantAllowedReasons(t *testing.T, f *fixture, calls []checkCall, _ []model.DecisionRecord, _ *auditPublisher) {
	t.Helper()
	require.NoError(t, calls[0].err)
	resp := calls[0].response
	require.True(t, resp.Results[0].Allow)
	require.Len(t, resp.Results[0].Reasons, 2)
	require.Contains(t, resp.Results[0].Reasons[0].Message, "can_update")
	require.Contains(t, resp.Results[0].Reasons[0].Message, "note:"+f.req.Checks[0].Resource.ID.String())
	require.Contains(t, resp.Results[0].Reasons[0].Message, "user:"+f.req.Subject.ID.String())
	require.Equal(t, "Allowed fields for note:update: text, title", resp.Results[0].Reasons[1].Message)
	require.Equal(t, []string{"title", "text", "title"}, f.req.Checks[0].Action.Attributes.FieldMask)
}

func wantEvaluationFailure(t *testing.T, resp model.CheckDecisionResponse) {
	t.Helper()
	require.Empty(t, resp)
}

func expectFailedDecisionSave(allowed bool) func(*fixture) {
	return func(f *fixture) {
		f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameRead}
		f.identity()
		f.relations.EXPECT().CheckRelation(gomock.Any(), "user:"+f.req.Subject.ID.String(), "can_view", "note:"+f.req.Checks[0].Resource.ID.String(), model.HigherConsistency).Return(allowed, nil)
		f.store.EXPECT().SaveDecision(gomock.Any(), gomock.Any()).Return(context.DeadlineExceeded)
	}
}

func wantSaveFailureAudit(result string) func(*testing.T, *attempt) {
	return func(t *testing.T, a *attempt) {
		t.Helper()
		require.Equal(t, stageSaveDecision, a.stage)
		require.Equal(t, result, a.checks[0][fieldDecision])
		require.NotEmpty(t, a.fields[fieldDecisionID])
		require.Equal(t, "pinned-model", a.fields[audit.KeyAuthorizationModelID])
	}
}

func wantDecisionStage(stage string) func(*testing.T, *attempt) {
	return func(t *testing.T, a *attempt) { t.Helper(); require.Equal(t, stage, a.stage) }
}

func wantDecisionHeaderError(message string) func(*testing.T, error) {
	return func(t *testing.T, err error) {
		t.Helper()

		var validation *model.DecisionValidationError
		require.ErrorAs(t, err, &validation)
		require.Equal(t, message, validation.Error())
	}
}

func wantParentRelation(parent string, outcome string) func(*testing.T, *fixture, []model.DecisionReason) {
	return func(t *testing.T, f *fixture, reasons []model.DecisionReason) {
		t.Helper()
		require.Len(t, reasons, 1)

		for _, text := range []string{outcome, "can_create_note", parent, "user:" + f.req.Subject.ID.String()} {
			require.Contains(t, reasons[0].Message, text)
		}

		require.NotContains(t, reasons[0].Message, f.req.Checks[0].Resource.ID.String())
	}
}

func expectParentRelation(space uuid.UUID, allow bool) func(*fixture) {
	parent := "space:" + space.String()

	return func(f *fixture) {
		f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameCreate}
		f.req.Checks[0].Resource.Attributes.SpaceID = &space
		f.relations.EXPECT().CheckRelation(gomock.Any(), "user:"+f.req.Subject.ID.String(), "can_create_note", parent, model.HigherConsistency).Return(allow, nil)
	}
}

func wantCheckError(cause error) checkResult {
	return func(t *testing.T, _ *fixture, calls []checkCall, _ []model.DecisionRecord, _ *auditPublisher) {
		t.Helper()
		require.ErrorIs(t, calls[0].err, cause)
		require.Empty(t, calls[0].response)
	}
}

func wantCheckMetadata(timestamp string, allow bool, want func(*testing.T, model.CheckDecisionRequest, model.DecisionRecord, map[string]any)) checkResult {
	return func(t *testing.T, f *fixture, calls []checkCall, records []model.DecisionRecord, pub *auditPublisher) {
		t.Helper()

		resp := calls[0].response
		require.NoError(t, calls[0].err)
		require.Equal(t, allow, resp.Results[0].Allow)
		require.Len(t, records, 1)
		require.Equal(t, resp.Results[0].Result, records[0].Checks[0].Result)
		require.Len(t, pub.data, 1)
		fields := checkTrustedDecisionFields(t, pub.data[0], resp, timestamp)
		require.Equal(t, string(f.req.Checks[0].Resource.Type)+":"+f.req.Checks[0].Resource.ID.String(), fields["resource"])
		want(t, f.req, records[0], fields)
	}
}

func wantAuditedValidationFailure(t *testing.T, f *fixture, calls []checkCall, records []model.DecisionRecord, pub *auditPublisher) {
	t.Helper()
	wantCheckError(model.ErrInvalidDecisionRequest)(t, f, calls, records, pub)
	require.Len(t, pub.data, 1)

	var event requestAuditEvent
	require.NoError(t, json.Unmarshal([]byte(pub.data[0]), &event))
	require.Equal(t, f.req.RequestID, event.RequestID)
	require.Equal(t, "invalid_request", event.ErrorCode)
	require.Equal(t, "bot", event.Context["caller"])
}

func expectSharedModelUnavailable(f *fixture, _ *[]model.DecisionRecord) {
	f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameCreate}
	f.req.Checks[0].Resource = model.DecisionResource{Type: model.ResourceTypeSpace, ID: uuid.New(), Attributes: model.DecisionResourceAttributes{SpaceType: new(model.SpaceKindShared)}}
	f.identity()
	f.relations.EXPECT().CheckModelAvailability(gomock.Any()).Return(context.DeadlineExceeded)
}

func expectSharedDecision(f *fixture, records *[]model.DecisionRecord) {
	f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameCreate}
	f.req.Checks[0].Resource = model.DecisionResource{Type: model.ResourceTypeSpace, ID: uuid.New(), Attributes: model.DecisionResourceAttributes{SpaceType: new(model.SpaceKindShared)}}
	f.identity()
	f.relations.EXPECT().CheckModelAvailability(gomock.Any()).Return(nil)
	f.captureRecords(records, 1)
}

func expectPersonalDecision(f *fixture, records *[]model.DecisionRecord) {
	f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameCreate}
	f.req.Checks[0].Resource = model.DecisionResource{Type: model.ResourceTypeSpace, ID: uuid.New(), Attributes: model.DecisionResourceAttributes{SpaceType: new(model.SpaceKindPersonal)}}
	f.req.Options.Consistency = new(model.MinimizeLatency)
	owner := "user:" + f.req.Subject.ID.String()
	f.identity()
	f.relations.EXPECT().CheckRelation(gomock.Any(), owner, model.RelationHasPersonalSpace, owner, model.HigherConsistency).Return(true, nil)
	f.captureRecords(records, 1)
}

func expectMemberDecision(f *fixture, records *[]model.DecisionRecord) {
	space := uuid.New()
	f.req.Checks[0].Resource = model.DecisionResource{Type: model.ResourceTypeMember, ID: uuid.New(), Attributes: model.DecisionResourceAttributes{SpaceID: &space}}
	f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameEdit, Attributes: model.DecisionActionAttributes{Role: new("admin")}}
	f.identity()
	actor := f.relations.EXPECT().CheckRelation(gomock.Any(), "user:"+f.req.Subject.ID.String(), "can_manage_members", "space:"+space.String(), model.HigherConsistency).Return(true, nil)
	f.relations.EXPECT().CheckRelation(gomock.Any(), "user:"+f.req.Checks[0].Resource.ID.String(), "owner", "space:"+space.String(), model.HigherConsistency).After(actor).Return(false, nil)
	f.captureRecords(records, 1)
}

func expectAllowedUpdate(f *fixture, _ *[]model.DecisionRecord) {
	f.req.Checks[0].Action.Attributes.FieldMask = []string{"title", "text", "title"}
	f.identity()
	first := f.primary(true, nil)
	f.fields.EXPECT().CheckFields("note", "update", []string{"title", "text", "title"}).After(first).Return([]string{}, nil)
	f.completed()
}

func expectAccessChange(f *fixture, records *[]model.DecisionRecord) {
	f.req.Options.IncludeReasons = false
	f.identity()
	f.identity()
	first := f.primary(true, nil)
	f.primary(false, nil).After(first)
	f.fields.EXPECT().CheckFields("note", "update", []string{"text", "title"}).After(first).Return([]string{}, nil)
	f.captureRecords(records, 2)
}

func expectMembershipEvaluation(f *fixture) {
	space := uuid.New()
	parent := "space:" + space.String()
	f.req.Checks[0].Resource = model.DecisionResource{Type: model.ResourceTypeMember, ID: uuid.New(), Attributes: model.DecisionResourceAttributes{SpaceID: &space}}
	f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameEdit, Attributes: model.DecisionActionAttributes{Role: new("admin")}}
	first := f.relations.EXPECT().CheckRelation(gomock.Any(), "user:"+f.req.Subject.ID.String(), "can_manage_members", parent, model.HigherConsistency).Return(true, nil)
	f.relations.EXPECT().CheckRelation(gomock.Any(), "user:"+f.req.Checks[0].Resource.ID.String(), string(model.RelationTypeOwner), parent, model.HigherConsistency).After(first).Return(false, nil)
}

func expectExistingPersonalSpace(f *fixture) {
	f.req.Checks[0].Action = model.DecisionAction{Name: model.ActionNameCreate}
	f.req.Checks[0].Resource.Type = model.ResourceTypeSpace
	f.req.Checks[0].Resource.Attributes.SpaceType = new(model.SpaceKindPersonal)
	owner := "user:" + f.req.Subject.ID.String()
	f.relations.EXPECT().CheckRelation(gomock.Any(), owner, model.RelationHasPersonalSpace, owner, model.HigherConsistency).Return(true, nil)
}

func wantOwnerReason(object, code string) func(*testing.T, []model.DecisionReason) {
	return func(t *testing.T, reasons []model.DecisionReason) {
		t.Helper()
		require.Len(t, reasons, 1)
		require.Equal(t, code, reasons[0].Code)
		require.Contains(t, reasons[0].Message, object)
	}
}

// TestCheckBatchAudit проверяет два независимых запрета и разрешение, включая
// конфликтующие с внутренними ID имена клиента и единственное событие на запрос.
func TestCheckBatchAudit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		expect  func(*fixture)
		wantErr error
		stage   string
	}{
		{"completed", func(f *fixture) { expectOwnerBatch(f, nil); f.completed() }, nil, stageCompleted},
		{"owner unavailable", func(f *fixture) { expectOwnerBatch(f, context.DeadlineExceeded) }, ErrOpenFGAUnavailable, stageCheckTargetOwner},
		{"store unavailable", func(f *fixture) {
			expectOwnerBatch(f, nil)
			f.store.EXPECT().SaveDecision(gomock.Any(), gomock.Any()).Return(context.DeadlineExceeded)
		}, ErrDecisionStoreUnavailable, stageSaveDecision},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, svc := newFixture(t)
			tc.expect(f)

			source, published := captureRequestAudit(t)

			var resp model.CheckDecisionResponse

			err := AuditRequest(t.Context(), source, OperationCheckDecision, uuid.New(), func(ctx context.Context) error {
				var checkErr error

				resp, checkErr = svc.Check(ctx, f.caller, f.req)

				return checkErr
			})
			require.ErrorIs(t, err, tc.wantErr)

			event := published()
			require.Equal(t, f.req.RequestID, event.RequestID)
			require.Equal(t, tc.stage, event.Context["stage"])

			if err != nil {
				require.Empty(t, resp)
				require.Equal(t, "failed", event.Status)
				require.Equal(t, tc.wantErr.Error(), event.ErrorCode)
			} else {
				require.Equal(t, "completed", event.Status)
				require.Equal(t, resp.DecisionID.String(), event.Context["decision_id"])
				require.Equal(t, model.ReasonProtectedSpaceOwner, resp.Results[0].Reasons[0].Code)
				require.Equal(t, model.ReasonDeniedByFGARelation, resp.Results[1].Reasons[0].Code)
				require.True(t, resp.Results[2].Allow)
			}

			requireBatchAudit(t, event.Context, tc.stage)
		})
	}
}

func expectOwnerBatch(f *fixture, ownerErr error) {
	f.identity()

	space := uuid.New()
	object := "space:" + space.String()
	user := "user:" + f.req.Subject.ID.String()

	primary := make([]model.RelationCheck, 0, 3)
	owners := make([]model.RelationCheck, 0, 2)

	f.req.Checks = nil
	f.req.Options.Consistency = new(model.MinimizeLatency)

	for i, id := range []string{"owner-2", "primary-0", "owner-0"} {
		target := uuid.New()
		f.req.Checks = append(f.req.Checks, model.DecisionCheck{CheckID: id, Action: model.DecisionAction{Name: model.ActionNameRemove}, Resource: model.DecisionResource{Type: model.ResourceTypeMember, ID: target, Attributes: model.DecisionResourceAttributes{SpaceID: &space}}})

		primary = append(primary, model.RelationCheck{ID: "primary-" + strconv.Itoa(i), User: user, Object: object, Relation: "can_manage_members"})
		if i != 1 {
			owners = append(owners, model.RelationCheck{ID: "owner-" + strconv.Itoa(i), User: "user:" + target.String(), Object: object, Relation: "owner"})
		}
	}

	first := f.relations.EXPECT().BatchCheck(gomock.Any(), primary, model.MinimizeLatency).Return([]bool{true, false, true}, nil)
	f.relations.EXPECT().BatchCheck(gomock.Any(), owners, model.MinimizeLatency).After(first).Return([]bool{true, false}, ownerErr)
}

func requireBatchAudit(t *testing.T, fields map[string]any, stage string) {
	t.Helper()
	require.Equal(t, float64(3), fields["checks_count"])
	checks := fields["checks"].([]any)
	require.Len(t, checks, 3)
	require.NotContains(t, checks[1], fieldTargetIsOwner)

	if stage == stageCheckTargetOwner {
		require.NotContains(t, fields, fieldDecisionID)

		for _, check := range checks {
			require.NotContains(t, check, fieldDecision)
			require.NotContains(t, check, fieldTargetIsOwner)
		}

		return
	}

	require.NotEmpty(t, fields[fieldDecisionID])
	require.Equal(t, float64(1), fields["allowed_count"])
	require.Equal(t, float64(2), fields["denied_count"])
	require.Equal(t, true, checks[0].(map[string]any)[fieldTargetIsOwner])
	require.Equal(t, false, checks[2].(map[string]any)[fieldTargetIsOwner])

	for i, id := range []string{"owner-2", "primary-0", "owner-0"} {
		detail := checks[i].(map[string]any)
		require.Equal(t, id, detail["check_id"])
		require.Equal(t, []string{"deny", "deny", "allow"}[i], detail[fieldDecision])
	}
}

func TestCheckInvalidSecondItem(t *testing.T) {
	t.Parallel()
	f, svc := newFixture(t)
	bad := f.req.Checks[0]
	bad.CheckID = "bad"
	bad.Action.Attributes.FieldMask = nil
	f.req.Checks = append(f.req.Checks, bad)
	source, published := captureRequestAudit(t)

	err := AuditRequest(t.Context(), source, OperationCheckDecision, uuid.New(), func(ctx context.Context) error {
		_, err := svc.Check(ctx, f.caller, f.req)
		return err
	})
	require.ErrorIs(t, err, model.ErrInvalidDecisionRequest)

	event := published()
	require.Equal(t, "checks[1].action.attributes.field_mask must be nonempty for update", event.Message)
	require.Equal(t, "validate_request", event.Context["stage"])
	require.NotContains(t, event.Context, "decision_id")
}

// TestCheckHundredItems проверяет единственную доставку аудита как при успехе,
// так и при отказе OpenFGA после пятидесяти уже вычисленных проверок.
func TestCheckHundredItems(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		expect func(*fixture)
		cause  error
	}{
		{"all allowed", func(f *fixture) { expectHundred(f, nil); f.completed() }, nil},
		{"second batch failed", func(f *fixture) { expectHundred(f, context.DeadlineExceeded) }, ErrOpenFGAUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, svc := newFixture(t)
			tc.expect(f)

			publisher := &auditPublisher{}

			response, err := auditedCheck(t, svc, newTestAuditor(t, publisher), f)
			require.ErrorIs(t, err, tc.cause)

			require.Len(t, publisher.data, 1)

			var event requestAuditEvent
			require.NoError(t, json.Unmarshal([]byte(publisher.data[0]), &event))
			require.Equal(t, f.req.RequestID, event.RequestID)
			require.Equal(t, float64(100), event.Context["checks_count"])

			if tc.cause != nil {
				require.Empty(t, response)
				require.Equal(t, CodeOpenFGAUnavailable, event.ErrorCode)
				require.Equal(t, stageCheckRelation, event.Context["stage"])
				require.NotContains(t, event.Context, "decision_id")
				require.NotContains(t, event.Context, "allowed_count")

				return
			}

			require.Len(t, response.Results, 100)
			require.Equal(t, response.DecisionID.String(), event.Context["decision_id"])
			require.Equal(t, float64(100), event.Context["allowed_count"])
			require.Equal(t, float64(0), event.Context["denied_count"])
		})
	}
}

func expectHundred(f *fixture, failure error) {
	f.identity()
	sample := f.req.Checks[0]
	sample.Action = model.DecisionAction{Name: model.ActionNameRead}
	f.req.Checks = make([]model.DecisionCheck, 100)
	allowed := make([]bool, 50)

	for i := range f.req.Checks {
		f.req.Checks[i] = sample
		f.req.Checks[i].CheckID = strconv.Itoa(i)
		allowed[i%len(allowed)] = true
	}

	first := f.relations.EXPECT().BatchCheck(gomock.Any(), gomock.Len(50), model.HigherConsistency).Return(allowed, nil)
	f.relations.EXPECT().BatchCheck(gomock.Any(), gomock.Len(50), model.HigherConsistency).After(first).Return(allowed, failure)
}

func TestOwnerRelations(t *testing.T) {
	t.Parallel()

	target := uuid.New()
	member := model.StoredCheck{
		DecisionCheck: model.DecisionCheck{Resource: model.DecisionResource{ID: target, Type: model.ResourceTypeMember}},
		CheckedObject: new("space:s"), CheckedRelation: new("can_manage_members"),
	}
	items := []model.StoredCheck{{}, member, member}

	for _, tc := range []struct {
		name    string
		primary []bool
		want    []indexedRelation
	}{
		{"no permitted members", []bool{true, false, false}, nil},
		{"only last member", []bool{true, false, true}, []indexedRelation{{index: 2, query: model.RelationCheck{
			ID: "owner-2", User: "user:" + target.String(), Object: "space:s", Relation: "owner",
		}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := ownerRelations(items, tc.primary)

			require.Equal(t, tc.want, got)
		})
	}
}
