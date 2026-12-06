package test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/api"
	"github.com/usememos/memos/store"
)

func TestSSOSignInRefusesToProvisionWithoutAnAccount(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()

	ctx := context.Background()
	mockIDP := newMockOAuthServer(t, "new-code", "new-token", map[string]any{
		"sub":  "alice",
		"name": "Alice Example",
	})
	defer mockIDP.Close()
	idpName := createTestingOAuthIdentityProvider(ctx, t, ts, mockIDP.URL, "new-provider")

	_, err := signInWithTestingSSO(ctx, ts, idpName, "new-code")
	require.Error(t, err)
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	users, listErr := ts.Store.ListUsers(ctx, &store.FindUser{})
	require.NoError(t, listErr)
	require.Empty(t, users)
	identities, listErr := ts.Store.ListUserIdentities(ctx, &store.FindUserIdentity{})
	require.NoError(t, listErr)
	require.Empty(t, identities)
}

func TestSSOSignInRefusesASecondAccount(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()

	ctx := context.Background()
	existingUser, err := ts.CreateRegularUser(ctx, "owner")
	require.NoError(t, err)

	mockIDP := newMockOAuthServer(t, "second-code", "second-token", map[string]any{
		"sub":   "alice",
		"name":  "SSO Alice",
		"email": "sso-alice@example.com",
	})
	defer mockIDP.Close()
	idpName := createTestingOAuthIdentityProvider(ctx, t, ts, mockIDP.URL, "second-provider")

	_, err = signInWithTestingSSO(ctx, ts, idpName, "second-code")
	require.Error(t, err)
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	users, err := ts.Store.ListUsers(ctx, &store.FindUser{})
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.Equal(t, existingUser.ID, users[0].ID)
	identities, err := ts.Store.ListUserIdentities(ctx, &store.FindUserIdentity{})
	require.NoError(t, err)
	require.Empty(t, identities)
}

func TestSSOSignInReusesLinkedUser(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()

	ctx := context.Background()
	mockIDP := newMockOAuthServer(t, "repeat-code", "repeat-token", map[string]any{
		"sub":  "alice",
		"name": "Alice Example",
	})
	defer mockIDP.Close()
	idpName := createTestingOAuthIdentityProvider(ctx, t, ts, mockIDP.URL, "repeat-provider")
	createLinkedSSOUser(ctx, t, ts, "repeat-provider", "alice", "owner")

	first, err := signInWithTestingSSO(ctx, ts, idpName, "repeat-code")
	require.NoError(t, err)
	second, err := signInWithTestingSSO(ctx, ts, idpName, "repeat-code")
	require.NoError(t, err)
	require.Equal(t, first.User.Name, second.User.Name)
	require.Equal(t, "owner", first.User.Username)

	users, err := ts.Store.ListUsers(ctx, &store.FindUser{})
	require.NoError(t, err)
	require.Len(t, users, 1)
	assertSingleSSOLink(ctx, t, ts, "repeat-provider", "alice", "owner")
}

func TestSSOSignInRejectsEmptyIdentifierWithoutCreatingUser(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()

	ctx := context.Background()
	mockIDP := newMockOAuthServer(t, "empty-code", "empty-token", map[string]any{"sub": ""})
	defer mockIDP.Close()
	idpName := createTestingOAuthIdentityProvider(ctx, t, ts, mockIDP.URL, "empty-identifier")

	// An empty subject must never provision an account. The OAuth2 layer rejects it
	// today, and resolveSSOUser guards it independently, so assert the invariant
	// that matters — no user or identity is created — rather than which layer's
	// error code surfaces.
	_, err := signInWithTestingSSO(ctx, ts, idpName, "empty-code")
	require.Error(t, err)
	require.NotEqual(t, codes.OK, status.Code(err))

	users, listErr := ts.Store.ListUsers(ctx, &store.FindUser{})
	require.NoError(t, listErr)
	require.Empty(t, users)
	identities, listErr := ts.Store.ListUserIdentities(ctx, &store.FindUserIdentity{})
	require.NoError(t, listErr)
	require.Empty(t, identities)
}

func TestSSOSignInAllowsLinkedUserWhenRegistrationDisabled(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()

	ctx := context.Background()
	mockIDP := newMockOAuthServer(t, "linked-code", "linked-token", map[string]any{"sub": "alice"})
	defer mockIDP.Close()
	idpName := createTestingOAuthIdentityProvider(ctx, t, ts, mockIDP.URL, "linked-provider")
	createLinkedSSOUser(ctx, t, ts, "linked-provider", "alice", "owner")
	_, err := ts.Store.UpsertInstanceSetting(ctx, &storepb.InstanceSetting{
		Key: storepb.InstanceSettingKey_GENERAL,
		Value: &storepb.InstanceSetting_GeneralSetting{
			GeneralSetting: &storepb.InstanceGeneralSetting{DisallowUserRegistration: true},
		},
	})
	require.NoError(t, err)

	response, err := signInWithTestingSSO(ctx, ts, idpName, "linked-code")
	require.NoError(t, err)
	require.Equal(t, "owner", response.User.Username)

	users, err := ts.Store.ListUsers(ctx, &store.FindUser{})
	require.NoError(t, err)
	require.Len(t, users, 1)
}

func createLinkedSSOUser(ctx context.Context, t *testing.T, ts *TestService, provider, externUID, username string) *store.User {
	t.Helper()

	user, err := ts.Store.CreateUserWithIdentity(ctx, &store.User{
		Username: username,
		Role:     store.RoleAdmin,
	}, &store.UserIdentity{
		Provider:  provider,
		ExternUID: externUID,
	})
	require.NoError(t, err)
	return user
}

func signInWithTestingSSO(ctx context.Context, ts *TestService, idpName, code string) (*apipb.SignInResponse, error) {
	return ts.Service.SignIn(api.WithHeaderCarrier(ctx), &apipb.SignInRequest{
		Credentials: &apipb.SignInRequest_SsoCredentials_{
			SsoCredentials: &apipb.SignInRequest_SsoCredentials{
				IdentityProvider: idpName,
				Code:             code,
				RedirectUri:      "http://localhost:8080/auth/callback",
			},
		},
	})
}

func assertSingleSSOLink(ctx context.Context, t *testing.T, ts *TestService, provider, externUID, username string) {
	t.Helper()

	identity, err := ts.Store.GetUserIdentity(ctx, &store.FindUserIdentity{
		Provider:  &provider,
		ExternUID: &externUID,
	})
	require.NoError(t, err)
	require.NotNil(t, identity)

	user, err := ts.Store.GetUser(ctx, &store.FindUser{ID: &identity.UserID})
	require.NoError(t, err)
	require.NotNil(t, user)
	require.Equal(t, username, user.Username)

	identities, err := ts.Store.ListUserIdentities(ctx, &store.FindUserIdentity{
		Provider:  &provider,
		ExternUID: &externUID,
	})
	require.NoError(t, err)
	require.Len(t, identities, 1)
}
