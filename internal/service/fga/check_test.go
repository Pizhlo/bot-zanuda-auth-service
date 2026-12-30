package fga

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"auth-service/internal/model"
	"auth-service/internal/service/fga/mocks"

	"github.com/golang/mock/gomock"
	openfga "github.com/openfga/go-sdk"
	sdk "github.com/openfga/go-sdk/client"
	"github.com/stretchr/testify/require"
)

func TestCheckRelation(t *testing.T) {
	t.Parallel()

	response := func(allowed bool) *sdk.ClientCheckResponse {
		return &sdk.ClientCheckResponse{CheckResponse: openfga.CheckResponse{Allowed: openfga.PtrBool(allowed)}}
	}
	wantResponse := func(wantAllowed bool, consistency openfga.ConsistencyPreference) func(*testing.T, *Client, *checkRequestStub, bool) {
		return func(t *testing.T, c *Client, stub *checkRequestStub, allowed bool) {
			t.Helper()
			require.Equal(t, wantAllowed, allowed)
			require.Equal(t, "pinned", c.ModelID())
			require.Equal(t, "pinned", *stub.GetOptions().AuthorizationModelId)
			require.Equal(t, sdk.ClientCheckRequest{User: "user:u", Relation: "can_view", Object: "note:n"}, *stub.GetBody())
			require.Equal(t, consistency, *stub.GetOptions().Consistency)
		}
	}

	wantFailure := func(t *testing.T, _ *Client, _ *checkRequestStub, allowed bool) {
		t.Helper()
		require.False(t, allowed)
	}

	for _, tt := range []struct {
		name        string
		consistency model.Consistency
		response    *sdk.ClientCheckResponse
		err         error
		expect      func(*testing.T, *mocks.MockSdkClient, *checkRequestStub)
		wantErr     require.ErrorAssertionFunc
		want        func(*testing.T, *Client, *checkRequestStub, bool)
	}{
		{"allow", model.HigherConsistency, response(true), nil, expectRelationCheck, require.NoError, wantResponse(true, "HIGHER_CONSISTENCY")},
		{"deny", model.MinimizeLatency, response(false), nil, expectRelationCheck, require.NoError, wantResponse(false, "MINIMIZE_LATENCY")},
		{"transport error", model.HigherConsistency, nil, io.ErrUnexpectedEOF, expectRelationCheck, func(t require.TestingT, err error, _ ...any) { require.ErrorIs(t, err, io.ErrUnexpectedEOF) }, wantFailure},
		{"deadline at SDK boundary", model.HigherConsistency, nil, nil, expectCheckTimeout, func(t require.TestingT, err error, _ ...any) { require.ErrorIs(t, err, context.DeadlineExceeded) }, wantFailure},
		{"missing allowed result", model.HigherConsistency, &sdk.ClientCheckResponse{}, nil, expectRelationCheck, requireModelError("missing allowed result"), wantFailure},
		{"empty", model.HigherConsistency, nil, nil, expectRelationCheck, requireModelError("empty response"), wantFailure},
		{"invalid", model.Consistency("bad"), nil, nil, func(*testing.T, *mocks.MockSdkClient, *checkRequestStub) {}, requireModelError("unsupported consistency"), wantFailure},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			api := mocks.NewMockSdkClient(gomock.NewController(t))
			c := &Client{fgaClient: api, modelID: "pinned", requestTimeout: time.Second}

			stub := &checkRequestStub{err: tt.err, response: tt.response}
			tt.expect(t, api, stub)

			allowed, err := c.CheckRelation(t.Context(), "user:u", "can_view", "note:n", tt.consistency)
			tt.wantErr(t, err)

			tt.want(t, c, stub, allowed)
		})
	}
}

func expectRelationCheck(t *testing.T, api *mocks.MockSdkClient, stub *checkRequestStub) {
	t.Helper()

	api.EXPECT().Check(gomock.Any()).DoAndReturn(func(ctx context.Context) sdk.SdkClientCheckRequestInterface {
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.Positive(t, time.Until(deadline))
		require.LessOrEqual(t, time.Until(deadline), time.Second)

		return stub
	})
}

func expectCheckTimeout(t *testing.T, api *mocks.MockSdkClient, stub *checkRequestStub) {
	t.Helper()
	api.EXPECT().Check(gomock.Any()).DoAndReturn(func(ctx context.Context) sdk.SdkClientCheckRequestInterface {
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.LessOrEqual(t, time.Until(deadline), time.Second)
		<-ctx.Done()
		stub.err = ctx.Err()

		return stub
	})
}

func TestBatchCheck(t *testing.T) {
	t.Parallel()

	const id = "01M78NFD09D1V5X8KYWX3AZDEG"

	queries := []model.RelationCheck{
		{ID: "a", User: "user:u", Object: "note:n", Relation: "can_view"},
		{ID: "b", User: "user:u", Object: "note:m", Relation: "can_view"},
	}
	invalid := func(message string) require.ErrorAssertionFunc {
		return func(t require.TestingT, err error, _ ...any) { require.ErrorContains(t, err, message) }
	}

	badResult, ambiguous := invalid("invalid batch result"), invalid("ambiguous batch response")
	for _, tc := range []struct {
		name, body string
		want       []bool
		wantErr    require.ErrorAssertionFunc
	}{
		{"reversed", `{"result":{"b":{"allowed":false},"a":{"allowed":true}}}`, []bool{true, false}, require.NoError},
		{"missing", `{"result":{"a":{"allowed":false}}}`, nil, invalid("unexpected batch result count")},
		{"unexpected", `{"result":{"a":{"allowed":false},"c":{"allowed":true}}}`, nil, badResult},
		{"ambiguous", `{"result":{"a":{"allowed":false},"a":{"allowed":true},"b":{"allowed":true}}}`, nil, ambiguous},
		{"missing boolean", `{"result":{"a":{},"b":{"allowed":true}}}`, nil, badResult},
		{"item error", `{"result":{"a":{"allowed":false,"error":{"message":"failed"}},"b":{"allowed":true}}}`, nil, badResult},
		{"noncanonical error", `{"result":{"a":{"allowed":true,"error":{"message":"failed"},"Error":null},"b":{"allowed":false}}}`, nil, ambiguous},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var sent openfga.BatchCheckRequest

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
					t.Errorf("decode request: %v", err)
				}

				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(server.Close)
			api, err := sdk.NewSdkClient(batchClientConfig(server.URL, id))
			require.NoError(t, err)

			c := Client{fgaClient: api, modelID: id, requestTimeout: time.Second}

			got, err := c.BatchCheck(t.Context(), queries, model.MinimizeLatency)
			tc.wantErr(t, err)

			server.Close()
			require.Equal(t, tc.want, got)
			require.Equal(t, id, sent.GetAuthorizationModelId())
			require.Equal(t, openfga.CONSISTENCYPREFERENCE_MINIMIZE_LATENCY, sent.GetConsistency())
			require.Len(t, sent.Checks, len(queries))

			for i, q := range queries {
				require.Equal(t, q.ID, sent.Checks[i].CorrelationId)
				require.Equal(t, q.Object, sent.Checks[i].TupleKey.Object)
			}
		})
	}
}

func TestBatchCheck_InvalidInput(t *testing.T) {
	t.Parallel()

	queries := []model.RelationCheck{{ID: "a"}, {ID: "b"}}

	for _, tc := range []struct {
		name    string
		input   []model.RelationCheck
		mode    model.Consistency
		message string
	}{
		{"empty ID", []model.RelationCheck{{}}, model.HigherConsistency, "ambiguous batch correlation"},
		{"duplicate ID", []model.RelationCheck{queries[0], queries[0]}, model.HigherConsistency, "ambiguous batch correlation"},
		{"bad consistency", queries, "unknown", "unsupported consistency"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			c := Client{fgaClient: mocks.NewMockSdkClient(gomock.NewController(t)), requestTimeout: time.Second}

			got, err := c.BatchCheck(t.Context(), tc.input, tc.mode)
			require.ErrorContains(t, err, tc.message)

			require.Nil(t, got)
		})
	}
}

func TestBatchCheck_Transport(t *testing.T) {
	t.Parallel()

	const id = "01M78NFD09D1V5X8KYWX3AZDEG"

	queries := []model.RelationCheck{
		{ID: "a", User: "user:u", Object: "note:n", Relation: "can_view"},
		{ID: "b", User: "user:u", Object: "note:m", Relation: "can_view"},
	}
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	api, err := sdk.NewSdkClient(batchClientConfig(server.URL, id))
	require.NoError(t, err)

	c := Client{fgaClient: api, modelID: id, requestTimeout: time.Second}

	got, err := c.BatchCheck(t.Context(), queries, model.HigherConsistency)
	require.ErrorContains(t, err, "batch check:")

	var transport *net.OpError
	require.ErrorAs(t, err, &transport)
	require.Equal(t, "dial", transport.Op)

	require.Nil(t, got)
}

func TestConsistencyPreference(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		mode    model.Consistency
		want    openfga.ConsistencyPreference
		wantErr require.ErrorAssertionFunc
	}{
		{model.HigherConsistency, openfga.CONSISTENCYPREFERENCE_HIGHER_CONSISTENCY, require.NoError},
		{model.MinimizeLatency, openfga.CONSISTENCYPREFERENCE_MINIMIZE_LATENCY, require.NoError},
		{"unknown", "", func(t require.TestingT, err error, _ ...any) {
			require.EqualError(t, err, "unsupported consistency: unknown")
		}},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			t.Parallel()

			got, err := consistencyPreference(tc.mode)
			tc.wantErr(t, err)

			require.Equal(t, tc.want, got)
		})
	}
}

func TestBatchTransportRoundTrip(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, path, body string
		status           int
		reject           bool
	}{
		{"restore body", "/batch-check", `{"result":{}}`, 200, false},
		{"malformed", "/batch-check", "{", 200, true},
		{"other path", "/check", "{}", 200, false},
		{"server error", "/batch-check", "unavailable", 503, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(server.Close)
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+tc.path, nil)
			require.NoError(t, err)

			transport := batchTransport{http.DefaultTransport}

			resp, err := transport.RoundTrip(req)
			if tc.reject {
				require.EqualError(t, err, "ambiguous batch response")
				require.Nil(t, resp)

				return
			}

			require.NoError(t, err)

			defer func() { require.NoError(t, resp.Body.Close()) }()

			require.Equal(t, tc.status, resp.StatusCode)
			got, err := io.ReadAll(resp.Body)
			require.NoError(t, err)

			require.Equal(t, tc.body, string(got))
		})
	}
}

func TestUniqueBatchObject(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"result":{"A":{},"a":{}}}`, true},
		{`{"result":{"a":{},"a":{}}}`, false},
		{`{"result":[]}`, false},
		{`{"result":{`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			t.Parallel()

			got := uniqueBatchObject(json.NewDecoder(strings.NewReader(tc.body)), 0)

			require.Equal(t, tc.want, got)
		})
	}
}

func TestValidBatchValue(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		depth     int
		key, body string
		want      bool
	}{
		{0, "result", "{}", true}, {0, "Result", "{}", false},
		{1, "ERROR", "{}", true}, {2, "allowed", "true", true}, {2, "Allowed", "true", false},
		{2, "error", "null", true}, {2, "eRrOr", "null", false}, {2, "error", "{", false},
	} {
		t.Run(tc.key, func(t *testing.T) {
			t.Parallel()

			got := validBatchValue(json.NewDecoder(strings.NewReader(tc.body)), tc.depth, tc.key)

			require.Equal(t, tc.want, got)
		})
	}
}

func batchClientConfig(url, id string) *sdk.ClientConfiguration {
	return &sdk.ClientConfiguration{
		ApiUrl: url, StoreId: id,
		// Сохраняем исходную ошибку транспорта без повторов SDK.
		RetryParams: &openfga.RetryParams{MaxRetry: 0, MinWaitInMs: 1},
		HTTPClient:  &http.Client{Transport: batchTransport{http.DefaultTransport}},
	}
}
