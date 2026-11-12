//nolint:funlen,dupl // тесты
package fga

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"auth-service/internal/model"
	"auth-service/internal/service/fga/mocks"
	"auth-service/internal/storage"
	"auth-service/pkg/audit"
	"auth-service/pkg/audit/testaudit"

	"github.com/golang/mock/gomock"
	"github.com/google/uuid"
	openfga "github.com/openfga/go-sdk"
	openFGAClient "github.com/openfga/go-sdk/client"
	"github.com/stretchr/testify/require"
)

type listStoresRequestStub struct {
	ctx      context.Context
	response *openFGAClient.ClientListStoresResponse
	err      error
	options  *openFGAClient.ClientListStoresOptions
}

func (s *listStoresRequestStub) Options(options openFGAClient.ClientListStoresOptions) openFGAClient.SdkClientListStoresRequestInterface {
	s.options = &options
	return s
}

func (s *listStoresRequestStub) Execute() (*openFGAClient.ClientListStoresResponse, error) {
	return s.response, s.err
}

func (s *listStoresRequestStub) GetContext() context.Context {
	return s.ctx
}

func (s *listStoresRequestStub) GetOptions() *openFGAClient.ClientListStoresOptions {
	return s.options
}

type createStoreRequestStub struct {
	ctx      context.Context
	response *openFGAClient.ClientCreateStoreResponse
	err      error
	body     *openFGAClient.ClientCreateStoreRequest
	options  *openFGAClient.ClientCreateStoreOptions
}

func (s *createStoreRequestStub) Options(options openFGAClient.ClientCreateStoreOptions) openFGAClient.SdkClientCreateStoreRequestInterface {
	s.options = &options
	return s
}

func (s *createStoreRequestStub) Body(body openFGAClient.ClientCreateStoreRequest) openFGAClient.SdkClientCreateStoreRequestInterface {
	s.body = &body
	return s
}

func (s *createStoreRequestStub) Execute() (*openFGAClient.ClientCreateStoreResponse, error) {
	return s.response, s.err
}

func (s *createStoreRequestStub) GetContext() context.Context {
	return s.ctx
}

func (s *createStoreRequestStub) GetOptions() *openFGAClient.ClientCreateStoreOptions {
	return s.options
}

func (s *createStoreRequestStub) GetBody() *openFGAClient.ClientCreateStoreRequest {
	return s.body
}

type readLatestAuthorizationModelRequestStub struct {
	ctx      context.Context
	response *openFGAClient.ClientReadAuthorizationModelResponse
	err      error
	options  *openFGAClient.ClientReadLatestAuthorizationModelOptions
}

func (s *readLatestAuthorizationModelRequestStub) Options(options openFGAClient.ClientReadLatestAuthorizationModelOptions) openFGAClient.SdkClientReadLatestAuthorizationModelRequestInterface {
	s.options = &options
	return s
}

func (s *readLatestAuthorizationModelRequestStub) Execute() (*openFGAClient.ClientReadAuthorizationModelResponse, error) {
	return s.response, s.err
}

//nolint:revive // реализуем чужой интерфейс
func (s *readLatestAuthorizationModelRequestStub) GetStoreIdOverride() *string {
	if s.options == nil {
		return nil
	}

	return s.options.StoreId
}

func (s *readLatestAuthorizationModelRequestStub) GetContext() context.Context {
	return s.ctx
}

func (s *readLatestAuthorizationModelRequestStub) GetOptions() *openFGAClient.ClientReadLatestAuthorizationModelOptions {
	return s.options
}

type writeAuthorizationModelRequestStub struct {
	ctx      context.Context
	response *openFGAClient.ClientWriteAuthorizationModelResponse
	err      error
	body     *openFGAClient.ClientWriteAuthorizationModelRequest
	options  *openFGAClient.ClientWriteAuthorizationModelOptions
}

func (s *writeAuthorizationModelRequestStub) Options(options openFGAClient.ClientWriteAuthorizationModelOptions) openFGAClient.SdkClientWriteAuthorizationModelRequestInterface {
	s.options = &options
	return s
}

func (s *writeAuthorizationModelRequestStub) Body(body openFGAClient.ClientWriteAuthorizationModelRequest) openFGAClient.SdkClientWriteAuthorizationModelRequestInterface {
	s.body = &body
	return s
}

func (s *writeAuthorizationModelRequestStub) Execute() (*openFGAClient.ClientWriteAuthorizationModelResponse, error) {
	return s.response, s.err
}

//nolint:revive // реализуем чужой интерфейс
func (s *writeAuthorizationModelRequestStub) GetStoreIdOverride() *string {
	if s.options == nil {
		return nil
	}

	return s.options.StoreId
}

func (s *writeAuthorizationModelRequestStub) GetBody() *openFGAClient.ClientWriteAuthorizationModelRequest {
	return s.body
}

func (s *writeAuthorizationModelRequestStub) GetOptions() *openFGAClient.ClientWriteAuthorizationModelOptions {
	return s.options
}

func (s *writeAuthorizationModelRequestStub) GetContext() context.Context {
	return s.ctx
}

type writeRequestStub struct {
	ctx      context.Context
	response *openFGAClient.ClientWriteResponse
	err      error
	body     *openFGAClient.ClientWriteRequest
	options  *openFGAClient.ClientWriteOptions
}

func (s *writeRequestStub) Options(options openFGAClient.ClientWriteOptions) openFGAClient.SdkClientWriteRequestInterface {
	s.options = &options
	return s
}

func (s *writeRequestStub) Body(body openFGAClient.ClientWriteRequest) openFGAClient.SdkClientWriteRequestInterface {
	s.body = &body
	return s
}

func (s *writeRequestStub) Execute() (*openFGAClient.ClientWriteResponse, error) {
	return s.response, s.err
}

//nolint:revive // реализуем чужой интерфейс
func (s *writeRequestStub) GetAuthorizationModelIdOverride() *string {
	if s.options == nil {
		return nil
	}

	return s.options.AuthorizationModelId
}

//nolint:revive // реализуем чужой интерфейс
func (s *writeRequestStub) GetStoreIdOverride() *string {
	if s.options == nil {
		return nil
	}

	return s.options.StoreId
}

func (s *writeRequestStub) GetBody() *openFGAClient.ClientWriteRequest {
	return s.body
}

func (s *writeRequestStub) GetOptions() *openFGAClient.ClientWriteOptions {
	return s.options
}

func (s *writeRequestStub) GetContext() context.Context {
	return s.ctx
}

type checkRequestStub struct {
	ctx      context.Context
	response *openFGAClient.ClientCheckResponse
	err      error
	body     *openFGAClient.ClientCheckRequest
	options  *openFGAClient.ClientCheckOptions
}

func (s *checkRequestStub) Options(options openFGAClient.ClientCheckOptions) openFGAClient.SdkClientCheckRequestInterface {
	s.options = &options
	return s
}

func (s *checkRequestStub) Body(body openFGAClient.ClientCheckRequest) openFGAClient.SdkClientCheckRequestInterface {
	s.body = &body
	return s
}

func (s *checkRequestStub) Execute() (*openFGAClient.ClientCheckResponse, error) {
	return s.response, s.err
}

//nolint:revive // реализуем чужой интерфейс
func (s *checkRequestStub) GetAuthorizationModelIdOverride() *string {
	if s.options == nil {
		return nil
	}

	return s.options.AuthorizationModelId
}

//nolint:revive // реализуем чужой интерфейс
func (s *checkRequestStub) GetStoreIdOverride() *string {
	if s.options == nil {
		return nil
	}

	return s.options.StoreId
}

func (s *checkRequestStub) GetBody() *openFGAClient.ClientCheckRequest {
	return s.body
}

func (s *checkRequestStub) GetOptions() *openFGAClient.ClientCheckOptions {
	return s.options
}

func (s *checkRequestStub) GetContext() context.Context {
	return s.ctx
}

func TestNewClient(t *testing.T) {
	t.Parallel()

	wantError := func(message string) require.ErrorAssertionFunc {
		return func(t require.TestingT, err error, _ ...any) { require.EqualError(t, err, "fga: "+message) }
	}
	wantNil := func(t *testing.T, got *Client, _ *mocks.MockuserRepo) { t.Helper(); require.Nil(t, got) }

	wantReady := func(id, name string) func(*testing.T, *Client, *mocks.MockuserRepo) {
		return func(t *testing.T, got *Client, repo *mocks.MockuserRepo) {
			t.Helper()
			require.Equal(t, &Client{requestTimeout: time.Second, apiURL: "http://localhost:8080", authorizationModel: "test", storeID: id, storeName: name, applyModelOnStart: true, userRepo: repo}, got)
		}
	}
	for _, tc := range []struct {
		name    string
		options []option
		wantErr require.ErrorAssertionFunc
		want    func(*testing.T, *Client, *mocks.MockuserRepo)
	}{
		{"store id and name", nil, require.NoError, wantReady("id", "name")},
		{"only store id", []option{WithStoreName("")}, require.NoError, wantReady("id", "")},
		{"only store name", []option{WithStoreID("")}, require.NoError, wantReady("", "name")},
		{"missing model", []option{WithAuthorizationModel("")}, wantError("authorization model is required"), wantNil},
		{"missing API URL", []option{WithAPIURL("")}, wantError("api url is required"), wantNil},
		{"missing store", []option{WithStoreID(""), WithStoreName("")}, wantError("store id or store name is required"), wantNil},
		{"missing user repo", []option{WithUserRepo(nil)}, wantError("user repo is required"), wantNil},
		{"zero request timeout", []option{WithRequestTimeout(0)}, wantError("request timeout must be positive"), wantNil},
		{"negative request timeout", []option{WithRequestTimeout(-time.Second)}, wantError("request timeout must be positive"), wantNil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo := mocks.NewMockuserRepo(gomock.NewController(t))
			opts := slices.Concat([]option{
				WithAPIURL("http://localhost:8080"), WithAuthorizationModel("test"),
				WithStoreID("id"), WithStoreName("name"), WithApplyModelOnStart(true),
				WithRequestTimeout(time.Second), WithUserRepo(repo),
			}, tc.options)

			got, err := NewClient(opts...)
			tc.wantErr(t, err)

			tc.want(t, got, repo)
		})
	}
}

func TestStop(t *testing.T) {
	t.Parallel()

	client := &Client{}

	require.NoError(t, client.Stop(t.Context()))
}

func TestFindStoreByName(t *testing.T) {
	t.Parallel()

	storeName := "test"
	storeID := "store-id"

	tests := []struct {
		name       string
		setupMocks func(t *testing.T, client *mocks.MockSdkClient) *listStoresRequestStub
		want       *openFGAClient.ClientListStoresResponse
		wantErr    require.ErrorAssertionFunc
	}{
		{
			name: "positive case: store found",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) *listStoresRequestStub {
				t.Helper()

				stub := &listStoresRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientListStoresResponse{
						Stores: []openfga.Store{
							{
								Id:   storeID,
								Name: storeName,
							},
						},
					},
				}
				client.EXPECT().ListStores(t.Context()).Return(stub)

				return stub
			},
			want: &openFGAClient.ClientListStoresResponse{
				Stores: []openfga.Store{
					{
						Id:   storeID,
						Name: storeName,
					},
				},
			},
			wantErr: require.NoError,
		},
		{
			name: "positive case: no stores found",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) *listStoresRequestStub {
				t.Helper()

				stub := &listStoresRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientListStoresResponse{
						Stores: []openfga.Store{},
					},
				}
				client.EXPECT().ListStores(t.Context()).Return(stub)

				return stub
			},
			want: &openFGAClient.ClientListStoresResponse{
				Stores: []openfga.Store{},
			},
			wantErr: require.NoError,
		},
		{
			name: "error case: list stores fails",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) *listStoresRequestStub {
				t.Helper()

				stub := &listStoresRequestStub{
					ctx: t.Context(),
					err: errors.New("list stores failed"),
				}
				client.EXPECT().ListStores(t.Context()).Return(stub)

				return stub
			},
			want: nil,
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error listing stores")
				require.ErrorContains(t, err, "list stores failed")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockClient := mocks.NewMockSdkClient(ctrl)
			userRepo := mocks.NewMockuserRepo(ctrl)
			stub := tt.setupMocks(t, mockClient)

			client := &Client{fgaClient: mockClient, userRepo: userRepo}

			got, err := client.findStoreByName(t.Context(), storeName)
			tt.wantErr(t, err)

			require.Equal(t, tt.want, got)

			require.NotNil(t, stub.options)
			require.NotNil(t, stub.options.Name)
			require.Equal(t, storeName, *stub.options.Name)
		})
	}
}

func TestCreateStore(t *testing.T) {
	t.Parallel()

	storeName := "test"
	storeID := "store-id"

	tests := []struct {
		name        string
		setupMocks  func(t *testing.T, client *mocks.MockSdkClient) *createStoreRequestStub
		wantStoreID string
		wantErr     require.ErrorAssertionFunc
	}{
		{
			name: "positive case: store created",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) *createStoreRequestStub {
				t.Helper()

				stub := &createStoreRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientCreateStoreResponse{
						Id:   storeID,
						Name: storeName,
					},
				}
				client.EXPECT().CreateStore(t.Context()).Return(stub)
				client.EXPECT().SetStoreId(storeID).Return(nil)

				return stub
			},
			wantStoreID: storeID,
			wantErr:     require.NoError,
		},
		{
			name: "error case: create store fails",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) *createStoreRequestStub {
				t.Helper()

				stub := &createStoreRequestStub{
					ctx: t.Context(),
					err: errors.New("create store failed"),
				}
				client.EXPECT().CreateStore(t.Context()).Return(stub)

				return stub
			},
			wantStoreID: "",
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error creating store")
				require.ErrorContains(t, err, "create store failed")
			},
		},
		{
			name: "error case: set store id fails",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) *createStoreRequestStub {
				t.Helper()

				stub := &createStoreRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientCreateStoreResponse{
						Id:   storeID,
						Name: storeName,
					},
				}
				client.EXPECT().CreateStore(t.Context()).Return(stub)
				client.EXPECT().SetStoreId(storeID).Return(errors.New("error setting store id"))

				return stub
			},
			wantStoreID: "",
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error setting store id")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockClient := mocks.NewMockSdkClient(ctrl)
			userRepo := mocks.NewMockuserRepo(ctrl)
			stub := tt.setupMocks(t, mockClient)

			client := &Client{
				fgaClient: mockClient,
				storeName: storeName,
				userRepo:  userRepo,
			}

			err := client.createStore(t.Context())
			tt.wantErr(t, err)
			require.Equal(t, tt.wantStoreID, client.storeID)

			require.NotNil(t, stub.body)
			require.Equal(t, storeName, stub.body.Name)
		})
	}
}

func TestResolveStore(t *testing.T) {
	t.Parallel()

	storeID := "test"
	storeName := "test"

	createClient := func(t *testing.T, client *mocks.MockSdkClient, clientStoreID string, userRepo *mocks.MockuserRepo) *Client {
		t.Helper()

		return &Client{
			fgaClient: client,
			storeID:   clientStoreID,
			storeName: storeName,
			userRepo:  userRepo,
		}
	}

	tests := []struct {
		name          string
		clientStoreID string
		setupMocks    func(t *testing.T, client *mocks.MockSdkClient)
		wantErr       require.ErrorAssertionFunc
	}{
		{
			name:          "positive case: storeID != nil",
			clientStoreID: storeID,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().SetStoreId(gomock.Any()).Return(nil).Do(func(id string) {
					require.Equal(t, storeID, id)
				})
			},
			wantErr: require.NoError,
		},
		{
			name:          "error case: storeID != nil",
			clientStoreID: storeID,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().SetStoreId(gomock.Any()).Return(errors.New("error setting store id")).Do(func(id string) {
					require.Equal(t, storeID, id)
				})
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error setting store id")
			},
		},
		{
			name:          "lists stores: store found",
			clientStoreID: "",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ListStores(t.Context()).Return(&listStoresRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientListStoresResponse{
						Stores: []openfga.Store{
							{
								Id:   storeID,
								Name: storeName,
							},
						},
					},
				})

				client.EXPECT().SetStoreId(storeID).Return(nil).Do(func(id string) {
					require.Equal(t, storeID, id)
				})
			},
			wantErr: require.NoError,
		},
		{
			name:          "lists stores: store not found",
			clientStoreID: "",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ListStores(t.Context()).Return(&listStoresRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientListStoresResponse{
						Stores: []openfga.Store{},
					},
				})

				client.EXPECT().CreateStore(t.Context()).Return(&createStoreRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientCreateStoreResponse{
						Id:   storeID,
						Name: storeName,
					},
				})

				client.EXPECT().SetStoreId(storeID).Return(nil).Do(func(id string) {
					require.Equal(t, storeID, id)
				})
			},
			wantErr: require.NoError,
		},
		{
			name:          "error case: list stores fails",
			clientStoreID: "",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ListStores(t.Context()).Return(&listStoresRequestStub{
					ctx: t.Context(),
					err: errors.New("list stores failed"),
				})
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error listing stores")
				require.ErrorContains(t, err, "list stores failed")
			},
		},
		{
			name:          "error case: create store fails",
			clientStoreID: "",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ListStores(t.Context()).Return(&listStoresRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientListStoresResponse{
						Stores: []openfga.Store{},
					},
				})

				client.EXPECT().CreateStore(t.Context()).Return(&createStoreRequestStub{
					ctx: t.Context(),
					err: errors.New("error creating store"),
				})
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error creating store")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			openFclient := mocks.NewMockSdkClient(ctrl)
			userRepo := mocks.NewMockuserRepo(ctrl)

			tt.setupMocks(t, openFclient)

			client := createClient(t, openFclient, tt.clientStoreID, userRepo)

			err := client.resolveStore(t.Context())
			tt.wantErr(t, err)
		})
	}
}

func TestResolveModel(t *testing.T) {
	t.Parallel()

	modelID := "model-id"

	tmpDir := t.TempDir()

	file, err := os.Create(filepath.Join(tmpDir, "auth-model.fga")) //nolint:gosec // тестовый временный файл
	require.NoError(t, err)

	defer func() {
		require.NoError(t, file.Close())
	}()

	authModelPath := file.Name()

	content := `
	model
  schema 1.1

type user
`
	_, err = file.WriteString(content)
	require.NoError(t, err)

	tests := []struct {
		name               string
		applyModelOnStart  bool
		authorizationModel string
		setupMocks         func(t *testing.T, client *mocks.MockSdkClient)
		wantModelID        string
		wantErr            require.ErrorAssertionFunc
	}{
		{
			name:              "positive case: read latest authorization model",
			applyModelOnStart: false,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ReadLatestAuthorizationModel(t.Context()).Return(&readLatestAuthorizationModelRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientReadAuthorizationModelResponse{
						AuthorizationModel: &openfga.AuthorizationModel{
							Id: modelID,
						},
					},
				})
				client.EXPECT().SetAuthorizationModelId(modelID).Return(nil)
			},
			wantModelID: modelID,
			wantErr:     require.NoError,
		},
		{
			name:              "error case: read latest authorization model fails",
			applyModelOnStart: false,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ReadLatestAuthorizationModel(t.Context()).Return(&readLatestAuthorizationModelRequestStub{
					ctx: t.Context(),
					err: errors.New("read failed"),
				})
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error reading latest authorization model")
			},
		},
		{
			name:               "positive case: apply model on start",
			applyModelOnStart:  true,
			authorizationModel: authModelPath,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().WriteAuthorizationModel(t.Context()).Return(&writeAuthorizationModelRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientWriteAuthorizationModelResponse{
						AuthorizationModelId: modelID,
					},
				})
				client.EXPECT().SetAuthorizationModelId(modelID).Return(nil)
			},
			wantModelID: modelID,
			wantErr:     require.NoError,
		},
		{
			name:               "error case: apply model on start fails",
			applyModelOnStart:  true,
			authorizationModel: "nonexistent.fga",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error applying model")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockClient := mocks.NewMockSdkClient(ctrl)
			tt.setupMocks(t, mockClient)

			client := &Client{
				fgaClient:          mockClient,
				authorizationModel: tt.authorizationModel,
				applyModelOnStart:  tt.applyModelOnStart,
			}

			err := client.resolveModel(t.Context())
			tt.wantErr(t, err)
			require.Equal(t, tt.wantModelID, client.modelID)
		})
	}
}

func TestApplyModelAndSetModelID(t *testing.T) {
	t.Parallel()

	modelID := "model-id"
	tmpDir := t.TempDir()

	file, err := os.Create(filepath.Join(tmpDir, "auth-model.fga")) //nolint:gosec // тестовый временный файл
	require.NoError(t, err)

	defer func() {
		require.NoError(t, file.Close())
	}()

	authModelPath := file.Name()

	content := `
	model
  schema 1.1

type user
`
	_, err = file.WriteString(content)
	require.NoError(t, err)

	tests := []struct {
		name               string
		authorizationModel string
		setupMocks         func(t *testing.T, client *mocks.MockSdkClient)
		wantModelID        string
		wantErr            require.ErrorAssertionFunc
	}{
		{
			name:               "positive case: model applied and model id set",
			authorizationModel: authModelPath,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().WriteAuthorizationModel(t.Context()).Return(&writeAuthorizationModelRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientWriteAuthorizationModelResponse{
						AuthorizationModelId: modelID,
					},
				})
				client.EXPECT().SetAuthorizationModelId(modelID).Return(nil)
			},
			wantModelID: modelID,
			wantErr:     require.NoError,
		},
		{
			name:               "error case: apply model fails",
			authorizationModel: "nonexistent.fga",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error applying model")
			},
		},
		{
			name:               "error case: set authorization model id fails",
			authorizationModel: authModelPath,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().WriteAuthorizationModel(t.Context()).Return(&writeAuthorizationModelRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientWriteAuthorizationModelResponse{
						AuthorizationModelId: modelID,
					},
				})
				client.EXPECT().SetAuthorizationModelId(modelID).Return(errors.New("set model id failed"))
			},
			wantModelID: modelID,
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "error setting authorization model id")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockClient := mocks.NewMockSdkClient(ctrl)
			tt.setupMocks(t, mockClient)

			client := &Client{
				fgaClient:          mockClient,
				authorizationModel: tt.authorizationModel,
			}

			err := client.applyModelAndSetModelID(t.Context())
			tt.wantErr(t, err)
			require.Equal(t, tt.wantModelID, client.modelID)
		})
	}
}

func TestReadLatestAuthorizationModelAndSetModelID(t *testing.T) {
	t.Parallel()

	modelID := "model-id"

	tests := []struct {
		name        string
		setupMocks  func(t *testing.T, client *mocks.MockSdkClient)
		wantModelID string
		wantErr     require.ErrorAssertionFunc
	}{
		{
			name: "positive case: latest model read and model id set",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ReadLatestAuthorizationModel(t.Context()).Return(&readLatestAuthorizationModelRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientReadAuthorizationModelResponse{
						AuthorizationModel: &openfga.AuthorizationModel{
							Id: modelID,
						},
					},
				})
				client.EXPECT().SetAuthorizationModelId(modelID).Return(nil)
			},
			wantModelID: modelID,
			wantErr:     require.NoError,
		},
		{
			name: "error case: read latest authorization model fails",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ReadLatestAuthorizationModel(t.Context()).Return(&readLatestAuthorizationModelRequestStub{
					ctx: t.Context(),
					err: errors.New("read failed"),
				})
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "read latest authorization model failed")
			},
		},
		{
			name: "error case: set authorization model id fails",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().ReadLatestAuthorizationModel(t.Context()).Return(&readLatestAuthorizationModelRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientReadAuthorizationModelResponse{
						AuthorizationModel: &openfga.AuthorizationModel{
							Id: modelID,
						},
					},
				})
				client.EXPECT().SetAuthorizationModelId(modelID).Return(errors.New("set model id failed"))
			},
			wantModelID: modelID,
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "set model id failed")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockClient := mocks.NewMockSdkClient(ctrl)
			tt.setupMocks(t, mockClient)

			client := &Client{fgaClient: mockClient}

			err := client.readLatestAuthorizationModelAndSetModelID(t.Context())
			tt.wantErr(t, err)
			require.Equal(t, tt.wantModelID, client.modelID)
		})
	}
}

func TestApplyModel(t *testing.T) {
	t.Parallel()

	modelID := "model-id"

	createValidModelFile := func(t *testing.T) string {
		t.Helper()

		path := filepath.Join(t.TempDir(), "auth-model.fga")
		content := `model
  schema 1.1

type user
`
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

		return path
	}

	createInvalidModelFile := func(t *testing.T) string {
		t.Helper()

		path := filepath.Join(t.TempDir(), "invalid.fga")
		require.NoError(t, os.WriteFile(path, []byte("not valid dsl"), 0o600))

		return path
	}

	tests := []struct {
		name               string
		authorizationModel func(t *testing.T) string
		setupMocks         func(t *testing.T, client *mocks.MockSdkClient)
		wantModelID        string
		wantErr            require.ErrorAssertionFunc
	}{
		{
			name:               "positive case: model written",
			authorizationModel: createValidModelFile,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().WriteAuthorizationModel(t.Context()).Return(&writeAuthorizationModelRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientWriteAuthorizationModelResponse{
						AuthorizationModelId: modelID,
					},
				})
			},
			wantModelID: modelID,
			wantErr:     require.NoError,
		},
		{
			name: "error case: read file fails",
			authorizationModel: func(t *testing.T) string {
				t.Helper()

				return "nonexistent.fga"
			},
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()
			},
			wantErr: func(tt require.TestingT, err error, i ...interface{}) {
				t.Helper()

				require.Error(tt, err)
				require.ErrorContains(tt, err, "read file")
			},
		},
		{
			name:               "error case: transform DSL fails",
			authorizationModel: createInvalidModelFile,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()
			},
			wantErr: func(tt require.TestingT, err error, i ...interface{}) {
				t.Helper()

				require.Error(tt, err)
				require.ErrorContains(tt, err, "transforming DSL model")
			},
		},
		{
			name:               "error case: write authorization model fails",
			authorizationModel: createValidModelFile,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) {
				t.Helper()

				client.EXPECT().WriteAuthorizationModel(t.Context()).Return(&writeAuthorizationModelRequestStub{
					ctx: t.Context(),
					err: errors.New("write failed"),
				})
			},
			wantErr: func(tt require.TestingT, err error, i ...interface{}) {
				t.Helper()

				require.Error(tt, err)
				require.ErrorContains(tt, err, "writing authorization model")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockClient := mocks.NewMockSdkClient(ctrl)
			tt.setupMocks(t, mockClient)

			client := &Client{
				fgaClient:          mockClient,
				authorizationModel: tt.authorizationModel(t),
			}

			err := client.applyModel(t.Context())
			tt.wantErr(t, err)
			require.Equal(t, tt.wantModelID, client.modelID)
		})
	}
}

func TestReadFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		setup   func(t *testing.T) string
		want    []byte
		wantErr require.ErrorAssertionFunc
	}{
		{
			name: "positive case: file read",
			setup: func(t *testing.T) string {
				t.Helper()

				path := filepath.Join(t.TempDir(), "model.fga")
				content := []byte("model\n  schema 1.1\n")
				require.NoError(t, os.WriteFile(path, content, 0o600))

				return path
			},
			want:    []byte("model\n  schema 1.1\n"),
			wantErr: require.NoError,
		},
		{
			name: "positive case: empty file",
			setup: func(t *testing.T) string {
				t.Helper()

				path := filepath.Join(t.TempDir(), "empty.fga")
				require.NoError(t, os.WriteFile(path, []byte{}, 0o600))

				return path
			},
			want:    []byte{},
			wantErr: require.NoError,
		},
		{
			name: "error case: file not found",
			setup: func(t *testing.T) string {
				t.Helper()

				return filepath.Join(t.TempDir(), "missing.fga")
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "open file")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := readFile(tt.setup(t))
			tt.wantErr(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestTransformDSLToJSON(t *testing.T) {
	t.Parallel()

	validDSL := []byte(`model
  schema 1.1

type user
`)

	tests := []struct {
		name    string
		data    []byte
		target  func() any
		assert  func(t *testing.T, v any)
		wantErr require.ErrorAssertionFunc
	}{
		{
			name: "positive case: valid DSL transformed",
			data: validDSL,
			target: func() any {
				return &openfga.WriteAuthorizationModelRequest{}
			},
			assert: func(t *testing.T, v any) {
				t.Helper()

				body, ok := v.(*openfga.WriteAuthorizationModelRequest)
				require.True(t, ok)
				require.Equal(t, "1.1", body.SchemaVersion)
				require.Len(t, body.TypeDefinitions, 1)
				require.Equal(t, "user", body.TypeDefinitions[0].Type)
			},
			wantErr: require.NoError,
		},
		{
			name: "error case: invalid DSL",
			data: []byte("not valid dsl"),
			target: func() any {
				return &openfga.WriteAuthorizationModelRequest{}
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "parsing DSL model")
			},
		},
		{
			name: "error case: unmarshal fails",
			data: validDSL,
			target: func() any {
				return new(int)
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "unmarshalling transformed model")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			target := tt.target()
			err := transformDSLToJSON(tt.data, target)
			tt.wantErr(t, err)

			if tt.assert != nil {
				tt.assert(t, target)
			}
		})
	}
}

func TestWriteAuthorizationModel(t *testing.T) {
	t.Parallel()

	modelID := "model-id"
	body := openfga.WriteAuthorizationModelRequest{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
		},
	}

	tests := []struct {
		name       string
		setupMocks func(t *testing.T, client *mocks.MockSdkClient) *writeAuthorizationModelRequestStub
		want       *openFGAClient.ClientWriteAuthorizationModelResponse
		wantErr    require.ErrorAssertionFunc
	}{
		{
			name: "positive case: model written",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) *writeAuthorizationModelRequestStub {
				t.Helper()

				stub := &writeAuthorizationModelRequestStub{
					ctx: t.Context(),
					response: &openFGAClient.ClientWriteAuthorizationModelResponse{
						AuthorizationModelId: modelID,
					},
				}
				client.EXPECT().WriteAuthorizationModel(t.Context()).Return(stub)

				return stub
			},
			want: &openFGAClient.ClientWriteAuthorizationModelResponse{
				AuthorizationModelId: modelID,
			},
			wantErr: require.NoError,
		},
		{
			name: "error case: write authorization model fails",
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient) *writeAuthorizationModelRequestStub {
				t.Helper()

				stub := &writeAuthorizationModelRequestStub{
					ctx: t.Context(),
					err: errors.New("write failed"),
				}
				client.EXPECT().WriteAuthorizationModel(t.Context()).Return(stub)

				return stub
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "fga:")
				require.ErrorContains(t, err, "write failed")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockClient := mocks.NewMockSdkClient(ctrl)
			stub := tt.setupMocks(t, mockClient)

			client := &Client{fgaClient: mockClient}

			got, err := client.writeAuthorizationModel(t.Context(), body)
			tt.wantErr(t, err)

			require.Equal(t, tt.want, got)

			require.NotNil(t, stub.body)
			require.Equal(t, body.SchemaVersion, stub.body.SchemaVersion)
			require.Len(t, stub.body.TypeDefinitions, 1)
			require.Equal(t, "user", stub.body.TypeDefinitions[0].Type)
		})
	}
}

func writeAPIError(t *testing.T, status int, code string) error {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": "write failed"})
	}))
	t.Cleanup(server.Close)

	sdkClient, err := openFGAClient.NewSdkClient(&openFGAClient.ClientConfiguration{
		ApiUrl: server.URL,
	})
	require.NoError(t, err)

	require.NoError(t, sdkClient.SetStoreId("01ARZ3NDEKTSV4RRFFQ69G5FAV"))

	_, err = sdkClient.Write(t.Context()).Body(openFGAClient.ClientWriteRequest{}).Execute()
	require.Error(t, err)

	return err
}

func TestUpdateResource(t *testing.T) {
	t.Parallel()

	modelID := "model-id"
	requestID := uuid.New()
	idempotencyKey := "idempotency-key"
	noteID := uuid.New()
	spaceID := uuid.New()
	ownerID := uuid.New()

	ownerObject := formatObject(model.Resource{ID: ownerID, Type: model.ResourceTypeUser})
	noteObject := formatObject(model.Resource{ID: noteID, Type: model.ResourceTypeNote})
	spaceObject := formatObject(model.Resource{ID: spaceID, Type: model.ResourceTypeSpace})

	createNoteRequest := model.UpdateResourceRequest{
		RequestID:      requestID,
		IdempotencyKey: idempotencyKey,
		Resource:       model.Resource{ID: noteID, Type: model.ResourceTypeNote},
		Operation:      model.OperationCreate,
		ChangeType:     model.ChangeTypeResourceAdded,
		Relations: model.Relation{
			Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
			Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
		},
		Context: model.Context{
			EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixNote, model.EventTypeOperationCreatedPostfix),
		},
	}

	wantNoteWrite := func(t *testing.T, stub *writeRequestStub) {
		t.Helper()

		require.NotNil(t, stub)
		require.NotNil(t, stub.body)
		require.Equal(t, []openFGAClient.ClientTupleKey{
			{
				User:     ownerObject,
				Relation: "owner",
				Object:   noteObject,
			},
			{
				User:     spaceObject,
				Relation: "space",
				Object:   noteObject,
			},
		}, stub.body.Writes)
		require.Nil(t, stub.body.Deletes)
		require.NotNil(t, stub.options)
		require.NotNil(t, stub.options.AuthorizationModelId)
		require.Equal(t, modelID, *stub.options.AuthorizationModelId)
	}
	skipWriteCheck := func(*testing.T, *writeRequestStub) {}

	startAudit := func(t *testing.T, source *resourceAuditCapture) (context.Context, func(error)) {
		t.Helper()
		ctx, attempt, err := audit.Begin(t.Context(), source, OperationUpdateResource, audit.StageReceiveRequest.String())
		require.NoError(t, err)

		return ctx, func(finalErr error) { attempt.Finish(ctx, &finalErr) }
	}
	noAuditCheck := func(*testing.T, audit.EventContext) {}
	wantIdentity := func(t *testing.T, fields audit.EventContext) {
		t.Helper()
		require.Equal(t, ownerID.String(), fields[audit.KeyUserID])
		require.Equal(t, "user:"+ownerID.String(), fields[audit.KeySubject])
	}
	noIdentity := func(t *testing.T, fields audit.EventContext) {
		t.Helper()
		require.NotContains(t, fields, audit.KeyUserID)
		require.NotContains(t, fields, audit.KeySubject)
	}
	spaceRequest := func(change model.ChangeType) model.UpdateResourceRequest {
		return model.UpdateResourceRequest{
			Resource:  model.Resource{Type: model.ResourceTypeSpace, ID: spaceID, Attributes: map[string]any{model.AttributeSpaceType: "shared"}},
			Relations: model.Relation{Owner: model.Resource{Type: model.ResourceTypeUser, ID: ownerID}},
			Operation: model.OperationCreate, ChangeType: change, Context: model.Context{EventType: model.FormatEventType(model.EventTypePrefixSpace, model.EventTypeOperationCreatedPostfix)},
		}
	}
	expectSpaceRead := func(readErr error) func(*testing.T, *mocks.MockSdkClient, *mocks.MockuserRepo) *writeRequestStub {
		return func(_ *testing.T, api *mocks.MockSdkClient, repo *mocks.MockuserRepo) *writeRequestStub {
			gomock.InOrder(repo.EXPECT().GetUserIDByTelegramID(gomock.Any(), "0").Return(ownerID, nil),
				api.EXPECT().Read(gomock.Any()).Return(&tupleReadStub{response: &openFGAClient.ClientReadResponse{}, err: readErr}))

			return nil
		}
	}

	tests := []struct {
		name       string
		startAudit func(*testing.T, *resourceAuditCapture) (context.Context, func(error))
		wantAudit  func(*testing.T, audit.EventContext)
		wantLog    []string
		req        model.UpdateResourceRequest
		setupMocks func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub
		want       model.UpdateResourceResponse
		wantErr    require.ErrorAssertionFunc
		wantWrite  func(*testing.T, *writeRequestStub)
	}{
		{
			name: "requires audit before user lookup",
			req:  createNoteRequest,
			startAudit: func(t *testing.T, _ *resourceAuditCapture) (context.Context, func(error)) {
				t.Helper()
				return t.Context(), func(error) {}
			},
			setupMocks: func(*testing.T, *mocks.MockSdkClient, *mocks.MockuserRepo) *writeRequestStub { return nil },
			wantWrite:  skipWriteCheck,
			wantAudit:  noIdentity,
			wantErr:    func(t require.TestingT, err error, _ ...any) { require.ErrorIs(t, err, audit.ErrMissingAttempt) },
		},
		{
			name:       "membership_added with create cannot create a missing space",
			req:        spaceRequest(model.ChangeTypeMembershipAdded),
			startAudit: startAudit,
			wantAudit:  wantIdentity,
			setupMocks: expectSpaceRead(nil),
			wantWrite:  skipWriteCheck,
			wantErr:    func(t require.TestingT, err error, _ ...any) { require.ErrorIs(t, err, ErrSpacePrivacy) },
		},
		{
			name:       "failed read blocks create before write",
			req:        spaceRequest(model.ChangeTypeResourceAdded),
			startAudit: startAudit,
			wantAudit:  wantIdentity,
			setupMocks: expectSpaceRead(context.DeadlineExceeded),
			wantWrite:  skipWriteCheck,
			wantErr:    func(t require.TestingT, err error, _ ...any) { require.ErrorIs(t, err, context.DeadlineExceeded) },
		},
		{
			startAudit: startAudit,
			wantAudit:  noAuditCheck,
			name:       "positive case: create note",
			req:        createNoteRequest,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				stub := &writeRequestStub{
					ctx:      t.Context(),
					response: &openFGAClient.ClientWriteResponse{},
				}
				client.EXPECT().Write(gomock.Any()).Return(stub)
				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).Return(uuid.New(), nil)

				return stub
			},
			want: model.UpdateResourceResponse{
				RequestID:      requestID,
				IdempotencyKey: idempotencyKey,
				Status:         model.StatusCompleted,
				Result:         model.ResultApplied,
				Resource:       createNoteRequest.Resource,
				WrittenTuples: []model.Tuple{
					{Subject: ownerObject, Relation: "owner", Resource: noteObject},
					{Subject: spaceObject, Relation: "space", Resource: noteObject},
				},
				DeletedTuples: []model.Tuple{},
				Meta: model.Meta{
					AuthModelID: modelID,
				},
			},
			wantErr:   require.NoError,
			wantWrite: wantNoteWrite,
		},
		{
			startAudit: startAudit,
			wantAudit:  noIdentity,
			name:       "error case: user not found",
			wantLog:    []string{"level=error", "cause=\"not found\""},
			req:        createNoteRequest,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).
					Return(uuid.Nil, storage.ErrNotFound)

				return nil
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.ErrorIs(t, err, ErrUserNotFound)
			},
			wantWrite: skipWriteCheck,
		},
		{
			startAudit: startAudit,
			wantAudit:  noAuditCheck,
			name:       "error case: get user id by telegram id fails",
			req:        createNoteRequest,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).
					Return(uuid.Nil, errors.New("db unavailable"))

				return nil
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "fga: error getting user id by telegram id")
				require.ErrorContains(t, err, "db unavailable")

				var detailed *DetailedError
				require.ErrorAs(t, err, &detailed)
				require.Equal(t, createNoteRequest.TelegramID, detailed.Value)
			},
			wantWrite: skipWriteCheck,
		},
		{
			startAudit: startAudit,
			wantAudit:  wantIdentity,
			name:       "error case: validate request fails",
			wantLog:    []string{"level=debug", "cause=\"owner is required\""},
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				},
				Context: model.Context{
					EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixNote, model.EventTypeOperationCreatedPostfix),
				},
			},
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).Return(ownerID, nil)

				return nil
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.ErrorIs(t, err, ErrOwnerRequired)
			},
			wantWrite: skipWriteCheck,
		},
		{
			startAudit: startAudit,
			wantAudit:  noAuditCheck,
			name:       "error case: invalid resource type",
			wantLog:    []string{"level=debug", "cause=\"invalid resource type\""},
			req: model.UpdateResourceRequest{
				Resource: model.Resource{ID: noteID, Type: "invalid"},
			},
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).Return(uuid.New(), nil)

				return nil
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "invalid resource type: invalid")
			},
			wantWrite: skipWriteCheck,
		},
		{
			startAudit: startAudit,
			wantAudit:  noAuditCheck,
			name:       "error case: convert request fails",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeResourceMoved,
				Relations: model.Relation{
					Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
					Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				},
				Context: model.Context{
					EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixNote, model.EventTypeOperationUpdatedPostfix),
				},
			},
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).Return(uuid.New(), nil)

				return nil
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "convert request to openfga tuples")
				require.ErrorContains(t, err, "unknown operation")
			},
			wantWrite: skipWriteCheck,
		},
		{
			startAudit: startAudit,
			wantAudit:  noAuditCheck,
			name:       "error case: write tuples fails",
			req:        createNoteRequest,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				stub := &writeRequestStub{
					ctx: t.Context(),
					err: errors.New("write failed"),
				}
				client.EXPECT().Write(gomock.Any()).Return(stub)
				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).Return(uuid.New(), nil)

				return stub
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "write tuples to openfga")
				require.ErrorContains(t, err, "write failed")
			},
			wantWrite: wantNoteWrite,
		},
		{
			startAudit: startAudit,
			wantAudit:  noAuditCheck,
			name:       "error case: resource already exists or not found",
			wantLog:    []string{"level=error", "write_failed_due_to_invalid_input"},
			req:        createNoteRequest,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				stub := &writeRequestStub{
					ctx: t.Context(),
					err: writeAPIError(t, http.StatusBadRequest, string(openfga.ERRORCODE_WRITE_FAILED_DUE_TO_INVALID_INPUT)),
				}
				client.EXPECT().Write(gomock.Any()).Return(stub)
				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).Return(uuid.New(), nil)

				return stub
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.ErrorIs(t, err, ErrResourceAlreadyExistsOrNotFound)
			},
			wantWrite: wantNoteWrite,
		},
		{
			startAudit: startAudit,
			wantAudit:  noAuditCheck,
			name:       "error case: fga validation error with other code",
			req:        createNoteRequest,
			setupMocks: func(t *testing.T, client *mocks.MockSdkClient, userRepo *mocks.MockuserRepo) *writeRequestStub {
				t.Helper()

				stub := &writeRequestStub{
					ctx: t.Context(),
					err: writeAPIError(t, http.StatusBadRequest, string(openfga.ERRORCODE_VALIDATION_ERROR)),
				}
				client.EXPECT().Write(gomock.Any()).Return(stub)
				userRepo.EXPECT().GetUserIDByTelegramID(gomock.Any(), strconv.Itoa(createNoteRequest.TelegramID)).Return(uuid.New(), nil)

				return stub
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.ErrorContains(t, err, "write tuples to openfga")
			},
			wantWrite: wantNoteWrite,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockClient := mocks.NewMockSdkClient(ctrl)
			userRepo := mocks.NewMockuserRepo(ctrl)
			stub := tt.setupMocks(t, mockClient, userRepo)

			client := &Client{
				fgaClient: mockClient,
				modelID:   modelID,
				userRepo:  userRepo, requestTimeout: time.Second,
			}

			var output bytes.Buffer

			opened, openErr := audit.NewAuditor(audit.WithOutput(&output)).Create(t.Context())
			require.NoError(t, openErr)

			source := &resourceAuditCapture{Event: opened, fields: audit.EventContext{}}
			ctx, finish := tt.startAudit(t, source)

			got, err := client.UpdateResource(ctx, tt.req)
			finish(err)

			for _, field := range tt.wantLog {
				require.Contains(t, output.String(), field)
			}

			tt.wantAudit(t, source.fields)
			tt.wantErr(t, err)
			require.Equal(t, tt.want, got)

			tt.wantWrite(t, stub)
		})
	}
}

func TestDetailedError_Error(t *testing.T) {
	t.Parallel()

	err := &DetailedError{
		Err:   errors.New("test error"),
		Value: "test value",
	}

	require.Equal(t, "test error", err.Error())
}

func TestValidateRequest(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	spaceID := uuid.New()
	noteID := uuid.New()
	reminderID := uuid.New()

	owner := model.Resource{ID: ownerID, Type: model.ResourceTypeUser}
	parent := model.Resource{ID: spaceID, Type: model.ResourceTypeSpace}

	tests := []struct {
		name string
		req  model.UpdateResourceRequest
		want *DetailedError
	}{
		{
			name: "positive case: note",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner:  owner,
					Parent: parent,
				},
				Context: model.Context{
					EventType: model.FormatEventType(model.EventTypePrefixNote, model.EventTypeOperationCreatedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "positive case: reminder",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner:  owner,
					Parent: parent,
				},
				Context: model.Context{
					EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixReminder, model.EventTypeOperationCreatedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "positive case: space",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner: owner,
				},
				Context: model.Context{
					EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixSpace, model.EventTypeOperationCreatedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "error case: resource is empty",
			req:  model.UpdateResourceRequest{},
			want: &DetailedError{
				Err:   ErrResourceEmpty,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: note validation fails",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Parent: parent,
				},
			},
			want: &DetailedError{
				Err:   ErrOwnerRequired,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: invalid resource type",
			req:  model.UpdateResourceRequest{Resource: model.Resource{ID: uuid.New(), Type: "invalid"}},
			want: &DetailedError{
				Err:   errors.New("invalid resource type: invalid"),
				Value: model.ResourceType("invalid"),
			},
		},
		{
			name: "error case: reminder validation fails",
			req:  model.UpdateResourceRequest{Resource: model.Resource{ID: uuid.New(), Type: model.ResourceTypeReminder}},
			want: &DetailedError{
				Err:   ErrOwnerRequired,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: space validation fails",
			req:  model.UpdateResourceRequest{Resource: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace}},
			want: &DetailedError{
				Err:   ErrOwnerRequired,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: user is not supported",
			req:  model.UpdateResourceRequest{Resource: model.Resource{ID: ownerID, Type: model.ResourceTypeUser}},
			want: &DetailedError{
				Err:   errors.New("invalid resource type: user"),
				Value: model.ResourceType(model.ResourceTypeUser),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &Client{}

			err := client.validateRequest(tt.req)
			if tt.want == nil {
				require.Nil(t, err)
				return
			}

			require.NotNil(t, err)
			require.Equal(t, tt.want.Message, err.Message)
			require.Equal(t, tt.want.Value, err.Value)
			require.EqualError(t, err.Err, tt.want.Err.Error())
		})
	}
}

func TestValidateNoteRequest(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	spaceID := uuid.New()
	noteID := uuid.New()

	validRelations := model.Relation{
		Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
		Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
	}

	validCreateReq := model.UpdateResourceRequest{
		Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
		Operation:  model.OperationCreate,
		ChangeType: model.ChangeTypeResourceAdded,
		Relations:  validRelations,
		Context: model.Context{
			EventType: model.FormatEventType(model.EventTypePrefixNote, model.EventTypeOperationCreatedPostfix),
		},
	}

	tests := []struct {
		name string
		req  model.UpdateResourceRequest
		want *DetailedError
	}{
		{
			name: "positive case: resource added",
			req:  validCreateReq,
			want: nil,
		},
		{
			name: "positive case: resource removed",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationDelete,
				ChangeType: model.ChangeTypeResourceRemoved,
				Relations:  validRelations,
				Context: model.Context{
					EventType: model.FormatEventType(model.EventTypePrefixNote, model.EventTypeOperationDeletedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "positive case: resource moved",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeResourceMoved,
				Relations:  validRelations,
				Context: model.Context{
					EventType: model.FormatEventType(model.EventTypePrefixNote, model.EventTypeOperationUpdatedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "error case: owner is required",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				},
			},
			want: &DetailedError{
				Err:   ErrOwnerRequired,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: owner type is invalid",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeSpace},
					Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				},
			},
			want: &DetailedError{
				Err:   ErrOwnerTypeInvalid,
				Value: model.Resource{ID: ownerID, Type: model.ResourceTypeSpace},
			},
		},
		{
			name: "error case: parent is required",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner: model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
				},
			},
			want: &DetailedError{
				Err:   ErrParentRequired,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: parent type is invalid",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
					Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeUser},
				},
			},
			want: &DetailedError{
				Err:   ErrParentTypeInvalid,
				Value: model.Resource{ID: spaceID, Type: model.ResourceTypeUser},
			},
		},
		{
			name: "error case: invalid change type",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeMembershipChanged,
				Relations:  validRelations,
			},
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "change type mismatch: expected one of `resource_added, resource_removed, resource_moved`, got `membership_changed`",
				Value:   model.ChangeTypeMembershipChanged,
			},
		},
		{
			name: "error case: change type and operation mismatch",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations:  validRelations,
			},
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "unexpected operation for change type: expected `create`, got `update`",
				Value:   model.OperationUpdate,
			},
		},
		{
			name: "error case: event type mismatch",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: noteID, Type: model.ResourceTypeNote},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations:  validRelations,
				Context: model.Context{
					EventType: model.FormatEventType(model.EventTypePrefixNote, model.EventTypeOperationUpdatedPostfix),
				},
			},
			want: &DetailedError{
				Err:     ErrEventTypeInvalid,
				Message: "event type mismatch: expected `NOTE_CREATED`, got `NOTE_UPDATED`",
				Value:   "NOTE_UPDATED",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &Client{}

			got := client.validateNoteRequest(tt.req)
			if tt.want == nil {
				require.Nil(t, got)
				return
			}

			require.NotNil(t, got)
			require.Equal(t, tt.want.Message, got.Message)
			require.Equal(t, tt.want.Value, got.Value)
			require.ErrorIs(t, got.Err, tt.want.Err)
		})
	}
}

func TestValidateReminderRequest(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	spaceID := uuid.New()
	reminderID := uuid.New()

	validRelations := model.Relation{
		Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
		Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
	}

	validCreateReq := model.UpdateResourceRequest{
		Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
		Operation:  model.OperationCreate,
		ChangeType: model.ChangeTypeResourceAdded,
		Relations:  validRelations,
		Context: model.Context{
			EventType: model.FormatEventType(model.EventTypePrefixReminder, model.EventTypeOperationCreatedPostfix),
		},
	}

	tests := []struct {
		name string
		req  model.UpdateResourceRequest
		want *DetailedError
	}{
		{
			name: "positive case: resource added",
			req:  validCreateReq,
			want: nil,
		},
		{
			name: "positive case: resource removed",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationDelete,
				ChangeType: model.ChangeTypeResourceRemoved,
				Relations:  validRelations,
				Context: model.Context{
					EventType: model.FormatEventType(model.EventTypePrefixReminder, model.EventTypeOperationDeletedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "positive case: resource moved",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeResourceMoved,
				Relations:  validRelations,
				Context: model.Context{
					EventType: model.FormatEventType(model.EventTypePrefixReminder, model.EventTypeOperationUpdatedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "error case: owner is required",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				},
			},
			want: &DetailedError{
				Err:   ErrOwnerRequired,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: owner type is invalid",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeSpace},
					Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				},
			},
			want: &DetailedError{
				Err:   ErrOwnerTypeInvalid,
				Value: model.Resource{ID: ownerID, Type: model.ResourceTypeSpace},
			},
		},
		{
			name: "error case: parent is required",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner: model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
				},
			},
			want: &DetailedError{
				Err:   ErrParentRequired,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: parent type is invalid",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
					Parent: model.Resource{ID: spaceID, Type: model.ResourceTypeUser},
				},
			},
			want: &DetailedError{
				Err:   ErrParentTypeInvalid,
				Value: model.Resource{ID: spaceID, Type: model.ResourceTypeUser},
			},
		},
		{
			name: "error case: invalid change type",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeMembershipChanged,
				Relations:  validRelations,
			},
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "change type mismatch: expected one of `resource_added, resource_removed, resource_moved`, got `membership_changed`",
				Value:   model.ChangeTypeMembershipChanged,
			},
		},
		{
			name: "error case: change type and operation mismatch",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations:  validRelations,
			},
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "unexpected operation for change type: expected `create`, got `update`",
				Value:   model.OperationUpdate,
			},
		},
		{
			name: "error case: invalid operation",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.Operation("unknown"),
				ChangeType: model.ChangeTypeResourceAdded,
				Relations:  validRelations,
			},
			want: &DetailedError{
				Err:     ErrOperationInvalid,
				Message: "operation mismatch: expected one of `create, update, delete`, got `unknown`",
				Value:   model.Operation("unknown"),
			},
		},
		{
			name: "error case: event type mismatch",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: reminderID, Type: model.ResourceTypeReminder},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations:  validRelations,
				Context: model.Context{
					EventType: model.FormatEventType(model.EventTypePrefixNote, model.EventTypeOperationCreatedPostfix),
				},
			},
			want: &DetailedError{
				Err:     ErrEventTypeInvalid,
				Message: "event type mismatch: expected `REMINDER_CREATED`, got `NOTE_CREATED`",
				Value:   "NOTE_CREATED",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &Client{}

			got := client.validateReminderRequest(tt.req)
			if tt.want == nil {
				require.Nil(t, got)
				return
			}

			require.NotNil(t, got)
			require.Equal(t, tt.want.Message, got.Message)
			require.Equal(t, tt.want.Value, got.Value)
			require.ErrorIs(t, got.Err, tt.want.Err)
		})
	}
}

func TestValidateSpaceRequest(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	spaceID := uuid.New()
	parentID := uuid.New()

	validRelations := model.Relation{
		Owner: model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
	}

	validCreateReq := model.UpdateResourceRequest{
		Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
		Operation:  model.OperationCreate,
		ChangeType: model.ChangeTypeResourceAdded,
		Relations:  validRelations,
		Context: model.Context{
			EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixSpace, model.EventTypeOperationCreatedPostfix),
		},
	}

	tests := []struct {
		name string
		req  model.UpdateResourceRequest
		want *DetailedError
	}{
		{
			name: "positive case: resource added",
			req:  validCreateReq,
			want: nil,
		},
		{
			name: "positive case: resource removed",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationDelete,
				ChangeType: model.ChangeTypeResourceRemoved,
				Relations:  validRelations,
				Context: model.Context{
					EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixSpace, model.EventTypeOperationDeletedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "positive case: membership changed",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeMembershipChanged,
				Relations:  validRelations,
				Context: model.Context{
					EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixSpace, model.EventTypeOperationUpdatedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "positive case: membership added",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeMembershipAdded,
				Relations:  validRelations,
				Context: model.Context{
					EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixSpace, model.EventTypeOperationCreatedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "positive case: membership removed",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationDelete,
				ChangeType: model.ChangeTypeMembershipRemoved,
				Relations:  validRelations,
				Context: model.Context{
					EventType: fmt.Sprintf("%s_%s", model.EventTypePrefixSpace, model.EventTypeOperationDeletedPostfix),
				},
			},
			want: nil,
		},
		{
			name: "error case: owner is required",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
			},
			want: &DetailedError{
				Err:   ErrOwnerRequired,
				Value: model.Resource{},
			},
		},
		{
			name: "error case: parent is not allowed",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations: model.Relation{
					Owner:  model.Resource{ID: ownerID, Type: model.ResourceTypeUser},
					Parent: model.Resource{ID: parentID, Type: model.ResourceTypeSpace},
				},
			},
			want: &DetailedError{
				Err:     ErrParentNotAllowed,
				Message: "spaces do not have parents, only owners",
				Value:   model.Resource{ID: parentID, Type: model.ResourceTypeSpace},
			},
		},
		{
			name: "error case: invalid change type",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeResourceMoved,
				Relations:  validRelations,
			},
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "change type mismatch: expected one of `resource_added, resource_removed, membership_changed, membership_added, membership_removed`, got `resource_moved`",
				Value:   model.ChangeTypeResourceMoved,
			},
		},
		{
			name: "error case: change type and operation mismatch",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationUpdate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations:  validRelations,
			},
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "unexpected operation for change type: expected `create`, got `update`",
				Value:   model.OperationUpdate,
			},
		},
		{
			name: "error case: invalid operation",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.Operation("unknown"),
				ChangeType: model.ChangeTypeResourceAdded,
				Relations:  validRelations,
			},
			want: &DetailedError{
				Err:     ErrOperationInvalid,
				Message: "operation mismatch: expected one of `create, update, delete`, got `unknown`",
				Value:   model.Operation("unknown"),
			},
		},
		{
			name: "error case: event type mismatch",
			req: model.UpdateResourceRequest{
				Resource:   model.Resource{ID: spaceID, Type: model.ResourceTypeSpace},
				Operation:  model.OperationCreate,
				ChangeType: model.ChangeTypeResourceAdded,
				Relations:  validRelations,
				Context: model.Context{
					EventType: "NOTE_CREATED",
				},
			},
			want: &DetailedError{
				Err:     ErrEventTypeInvalid,
				Message: "event type mismatch: expected `SPACE_CREATED`, got `NOTE_CREATED`",
				Value:   "NOTE_CREATED",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &Client{}

			got := client.validateSpaceRequest(tt.req)
			if tt.want == nil {
				require.Nil(t, got)
				return
			}

			require.NotNil(t, got)
			require.Equal(t, tt.want.Message, got.Message)
			require.Equal(t, tt.want.Value, got.Value)
			require.ErrorIs(t, got.Err, tt.want.Err)
		})
	}
}

func TestCheckOperation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		changeType model.ChangeType
		operation  model.Operation
		want       *DetailedError
	}{
		{
			name:       "positive case: resource added -> create",
			changeType: model.ChangeTypeResourceAdded,
			operation:  model.OperationCreate,
			want:       nil,
		},
		{
			name:       "positive case: resource removed -> delete",
			changeType: model.ChangeTypeResourceRemoved,
			operation:  model.OperationDelete,
			want:       nil,
		},
		{
			name:       "positive case: resource moved -> update",
			changeType: model.ChangeTypeResourceMoved,
			operation:  model.OperationUpdate,
			want:       nil,
		},
		{
			name:       "positive case: membership changed -> update",
			changeType: model.ChangeTypeMembershipChanged,
			operation:  model.OperationUpdate,
			want:       nil,
		},
		{
			name:       "positive case: membership added -> create",
			changeType: model.ChangeTypeMembershipAdded,
			operation:  model.OperationCreate,
			want:       nil,
		},
		{
			name:       "positive case: membership removed -> delete",
			changeType: model.ChangeTypeMembershipRemoved,
			operation:  model.OperationDelete,
			want:       nil,
		},
		{
			name:       "error case: resource added with update",
			changeType: model.ChangeTypeResourceAdded,
			operation:  model.OperationUpdate,
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "unexpected operation for change type: expected `create`, got `update`",
				Value:   model.OperationUpdate,
			},
		},
		{
			name:       "error case: resource removed with create",
			changeType: model.ChangeTypeResourceRemoved,
			operation:  model.OperationCreate,
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "unexpected operation for change type: expected `delete`, got `create`",
				Value:   model.OperationCreate,
			},
		},
		{
			name:       "error case: resource moved with delete",
			changeType: model.ChangeTypeResourceMoved,
			operation:  model.OperationDelete,
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "unexpected operation for change type: expected `update`, got `delete`",
				Value:   model.OperationDelete,
			},
		},
		{
			name:       "error case: unknown change type",
			changeType: model.ChangeType("unknown"),
			operation:  model.OperationCreate,
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "unexpected operation for change type: expected ``, got `create`",
				Value:   model.OperationCreate,
			},
		},
		{
			name:       "error case: empty operation",
			changeType: model.ChangeTypeResourceAdded,
			operation:  "",
			want: &DetailedError{
				Err:     ErrOperationInvalid,
				Message: "operation mismatch: expected one of `create, update, delete`, got ``",
				Value:   model.Operation(""),
			},
		},
		{
			name:       "error case: unknown operation",
			changeType: model.ChangeTypeResourceAdded,
			operation:  model.Operation("unknown"),
			want: &DetailedError{
				Err:     ErrOperationInvalid,
				Message: "operation mismatch: expected one of `create, update, delete`, got `unknown`",
				Value:   model.Operation("unknown"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := checkOperation(tt.changeType, tt.operation)
			if tt.want == nil {
				require.Nil(t, got)
				return
			}

			require.NotNil(t, got)
			require.Equal(t, tt.want.Message, got.Message)
			require.Equal(t, tt.want.Value, got.Value)
			require.ErrorIs(t, got.Err, tt.want.Err)
		})
	}
}

func TestCheckChangeType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		changeType model.ChangeType
		want       *DetailedError
	}{
		{
			name:       "positive case: resource added",
			changeType: model.ChangeTypeResourceAdded,
			want:       nil,
		},
		{
			name:       "positive case: resource removed",
			changeType: model.ChangeTypeResourceRemoved,
			want:       nil,
		},
		{
			name:       "positive case: resource moved",
			changeType: model.ChangeTypeResourceMoved,
			want:       nil,
		},
		{
			name:       "error case: membership changed",
			changeType: model.ChangeTypeMembershipChanged,
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "change type mismatch: expected one of `resource_added, resource_removed, resource_moved`, got `membership_changed`",
				Value:   model.ChangeTypeMembershipChanged,
			},
		},
		{
			name:       "error case: membership added",
			changeType: model.ChangeTypeMembershipAdded,
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "change type mismatch: expected one of `resource_added, resource_removed, resource_moved`, got `membership_added`",
				Value:   model.ChangeTypeMembershipAdded,
			},
		},
		{
			name:       "error case: empty change type",
			changeType: "",
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "change type mismatch: expected one of `resource_added, resource_removed, resource_moved`, got ``",
				Value:   model.ChangeType(""),
			},
		},
		{
			name:       "error case: unknown change type",
			changeType: model.ChangeType("unknown"),
			want: &DetailedError{
				Err:     ErrChangeTypeInvalid,
				Message: "change type mismatch: expected one of `resource_added, resource_removed, resource_moved`, got `unknown`",
				Value:   model.ChangeType("unknown"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := checkChangeType(tt.changeType, []model.ChangeType{model.ChangeTypeResourceAdded, model.ChangeTypeResourceRemoved, model.ChangeTypeResourceMoved})
			if tt.want == nil {
				require.Nil(t, got)
				return
			}

			require.NotNil(t, got)
			require.Equal(t, tt.want.Message, got.Message)
			require.Equal(t, tt.want.Value, got.Value)
			require.ErrorIs(t, got.Err, tt.want.Err)
		})
	}
}

func TestCheckEventType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		operation model.Operation
		eventType string
		want      *DetailedError
	}{
		{
			name:      "positive case: create -> NOTE_CREATED",
			operation: model.OperationCreate,
			eventType: fmt.Sprintf("%s_%s", model.EventTypePrefixNote, model.EventTypeOperationCreatedPostfix),
			want:      nil,
		},
		{
			name:      "positive case: delete -> NOTE_DELETED",
			operation: model.OperationDelete,
			eventType: fmt.Sprintf("%s_%s", model.EventTypePrefixNote, model.EventTypeOperationDeletedPostfix),
			want:      nil,
		},
		{
			name:      "positive case: update -> NOTE_UPDATED",
			operation: model.OperationUpdate,
			eventType: fmt.Sprintf("%s_%s", model.EventTypePrefixNote, model.EventTypeOperationUpdatedPostfix),
			want:      nil,
		},
		{
			name:      "error case: create with NOTE_UPDATED",
			operation: model.OperationCreate,
			eventType: "NOTE_UPDATED",
			want: &DetailedError{
				Err:     ErrEventTypeInvalid,
				Message: "event type mismatch: expected `NOTE_CREATED`, got `NOTE_UPDATED`",
				Value:   "NOTE_UPDATED",
			},
		},
		{
			name:      "error case: delete with NOTE_CREATED",
			operation: model.OperationDelete,
			eventType: "NOTE_CREATED",
			want: &DetailedError{
				Err:     ErrEventTypeInvalid,
				Message: "event type mismatch: expected `NOTE_DELETED`, got `NOTE_CREATED`",
				Value:   "NOTE_CREATED",
			},
		},
		{
			name:      "error case: update with empty event type",
			operation: model.OperationUpdate,
			eventType: "",
			want: &DetailedError{
				Err:     ErrEventTypeInvalid,
				Message: "event type mismatch: expected `NOTE_UPDATED`, got ``",
				Value:   "",
			},
		},
		{
			name:      "error case: unknown operation",
			operation: model.Operation("unknown"),
			eventType: "NOTE_CREATED",
			want: &DetailedError{
				Err:     ErrEventTypeInvalid,
				Message: "event type mismatch: expected `NOTE_`, got `NOTE_CREATED`",
				Value:   "NOTE_CREATED",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := checkEventType(tt.operation, tt.eventType, model.EventTypePrefixNote)
			if tt.want == nil {
				require.Nil(t, got)
				return
			}

			require.NotNil(t, got)
			require.Equal(t, tt.want.Message, got.Message)
			require.Equal(t, tt.want.Value, got.Value)
			require.ErrorIs(t, got.Err, tt.want.Err)
		})
	}
}

func TestWithRequestTimeout(t *testing.T) {
	t.Parallel()

	var c Client

	WithRequestTimeout(time.Second)(&c)

	require.Equal(t, time.Second, c.requestTimeout)
}

func TestConnect(t *testing.T) {
	t.Parallel()

	c := Client{apiURL: "://invalid", requestTimeout: time.Second}
	require.Error(t, c.Connect(t.Context()))
}

func TestTupleWriteFailure(t *testing.T) {
	t.Parallel()

	duplicate := writeAPIError(t, http.StatusBadRequest, string(openfga.ERRORCODE_WRITE_FAILED_DUE_TO_INVALID_INPUT))
	aborted := writeAPIError(t, http.StatusConflict, string(openfga.INTERNALERRORCODE_ABORTED))
	unknownConflict := writeAPIError(t, http.StatusConflict, "unrecognized")
	invalid := writeAPIError(t, http.StatusBadRequest, string(openfga.ERRORCODE_VALIDATION_ERROR))

	wantConflict := func(t *testing.T, err error) {
		t.Helper()
		require.ErrorIs(t, err, ErrResourceAlreadyExistsOrNotFound)
	}

	for _, tc := range []struct {
		name  string
		cause error
		want  func(*testing.T, error)
	}{
		{"duplicate tuple", duplicate, wantConflict},
		{"aborted transaction", fmt.Errorf("SDK write: %w", aborted), wantConflict},
		{"other conflict", unknownConflict, func(t *testing.T, err error) {
			t.Helper()

			var sdkErr openfga.FgaApiError
			require.ErrorAs(t, err, &sdkErr)
			require.Equal(t, "unrecognized", sdkErr.ResponseCode())
		}},
		{"other validation error", invalid, func(t *testing.T, err error) {
			t.Helper()

			var sdkErr openfga.FgaApiValidationError
			require.ErrorAs(t, err, &sdkErr)
			require.Equal(t, openfga.ERRORCODE_VALIDATION_ERROR, sdkErr.ResponseCode())
		}},
		{"transport error", context.DeadlineExceeded, func(t *testing.T, err error) {
			t.Helper()
			require.ErrorIs(t, err, context.DeadlineExceeded)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, attempt, err := audit.Begin(t.Context(), testaudit.NewAuditor(t), OperationUpdateResource, stageWriteTuples)
			require.NoError(t, err)

			got := tupleWriteFailure(attempt, tc.cause)

			var detail *DetailedError
			require.ErrorAs(t, got, &detail)
			tc.want(t, got)
		})
	}
}

// resourceAuditCapture сохраняет контекст единственной попытки в памяти.
type resourceAuditCapture struct {
	audit.Event
	fields audit.EventContext
}

func (s *resourceAuditCapture) Create(context.Context) (audit.Event, error) { return s, nil }

func (s *resourceAuditCapture) AppendContext(fields audit.EventContext) {
	for k, v := range fields {
		s.fields[k] = v
	}
}

func TestModelID(t *testing.T) {
	t.Parallel()

	c := Client{modelID: "pinned"}
	require.Equal(t, "pinned", c.ModelID())
}

func TestResourceAuditFields(t *testing.T) {
	t.Parallel()

	req := model.UpdateResourceRequest{
		Resource:   model.Resource{ID: uuid.New(), Type: model.ResourceTypeNote},
		DecisionID: uuid.New(), Operation: model.OperationCreate, ChangeType: model.ChangeTypeResourceAdded,
		Relations: model.Relation{Owner: model.Resource{ID: uuid.New(), Type: model.ResourceTypeUser}, Parent: model.Resource{ID: uuid.New(), Type: model.ResourceTypeSpace}},
	}

	require.Equal(t, audit.EventContext{
		"resource_id": req.Resource.ID.String(), "resource_type": "note", "resource_operation": "create", "change_type": "resource_added",
		"decision_id": req.DecisionID.String(), "parent_space_id": req.Relations.Parent.ID.String(), "owner_id": req.Relations.Owner.ID.String(),
	}, resourceAuditFields(req))
	require.Empty(t, resourceAuditFields(model.UpdateResourceRequest{Operation: "untrusted", ChangeType: "private", Resource: model.Resource{Type: "secret"}}))
}
