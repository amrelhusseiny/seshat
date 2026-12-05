package test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/api"
	"github.com/usememos/memos/store"
)

func TestCreateUserRegistration(t *testing.T) {
	ctx := context.Background()

	t.Run("CreateUser creates the one admin account on first setup", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		created, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
			User: &apipb.User{
				Username: "newuser",
				Email:    "newuser@example.com",
				Password: "password123",
			},
		})
		require.NoError(t, err)
		require.Equal(t, apipb.User_ADMIN, created.Role, "the first account owns the instance")
	})

	t.Run("CreateUser refuses a second account", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		_, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
			User: &apipb.User{Username: "owner", Email: "owner@example.com", Password: "password123"},
		})
		require.NoError(t, err)
		ownerUsername := "owner"
		owner, err := ts.Store.GetUser(ctx, &store.FindUser{Username: &ownerUsername})
		require.NoError(t, err)

		// Neither a guest, the owner, nor the service account can add another
		// account to a single-user deployment.
		for name, callCtx := range map[string]context.Context{
			"guest": ctx,
			"owner": ts.CreateUserContext(ctx, owner.ID),
		} {
			_, err := ts.Service.CreateUser(callCtx, &apipb.CreateUserRequest{
				User: &apipb.User{Username: "second-" + name, Email: name + "@example.com", Password: "password123"},
			})
			require.Equal(t, codes.PermissionDenied, status.Code(err), "caller %s", name)
		}

		_, err = ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
			User:         &apipb.User{Username: "preview", Email: "preview@example.com", Password: "password123"},
			ValidateOnly: true,
		})
		require.Equal(t, codes.PermissionDenied, status.Code(err), "validate_only gives the same answer")
	})

	t.Run("CreateUser rejects empty password", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		_, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
			User: &apipb.User{
				Username: "newuser",
				Email:    "newuser@example.com",
				Password: "",
			},
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "password must not be empty")
	})

	t.Run("CreateUser rejects invalid writable usernames", func(t *testing.T) {
		for _, username := range []string{"alice@example.com", "legacy_user"} {
			t.Run(username, func(t *testing.T) {
				ts := NewTestService(t)
				defer ts.Cleanup()

				_, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
					User: &apipb.User{
						Username: username,
						Email:    "newuser@example.com",
						Password: "password123",
					},
				})
				require.Error(t, err)
				require.Contains(t, err.Error(), "invalid username")
			})
		}
	})

	t.Run("CreateUser validate only rejects invalid writable username", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		_, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
			User: &apipb.User{
				Username: "alice@example.com",
				Email:    "newuser@example.com",
				Password: "password123",
			},
			ValidateOnly: true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "invalid username")
	})

	t.Run("CreateUser requires user_id to match username", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		_, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
			User: &apipb.User{
				Username: "alice",
				Email:    "alice@example.com",
				Password: "password123",
			},
			UserId: "bob",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "user_id must match user.username")
	})

	t.Run("UpdateUser rejects empty password", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		user, err := ts.CreateRegularUser(ctx, "alice")
		require.NoError(t, err)

		authCtx := ts.CreateUserContext(ctx, user.ID)
		_, err = ts.Service.UpdateUser(authCtx, &apipb.UpdateUserRequest{
			User: &apipb.User{
				Name:     api.BuildUserName(user.Username),
				Password: "",
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"password"}},
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "password must not be empty")
	})

	t.Run("UpdateUser rejects missing user message", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		user, err := ts.CreateRegularUser(ctx, "missing-message")
		require.NoError(t, err)

		authCtx := ts.CreateUserContext(ctx, user.ID)
		_, err = ts.Service.UpdateUser(authCtx, &apipb.UpdateUserRequest{
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"display_name"}},
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "user is required")
	})

	t.Run("CreateUser concurrent first setup creates one admin", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		const workers = 12
		var wg sync.WaitGroup
		for i := range workers {
			wg.Go(func() {
				_, _ = ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
					User: &apipb.User{
						Username: fmt.Sprintf("setup-user-%d", i),
						Email:    "setup-user@example.com",
						Password: "password123",
					},
				})
			})
		}
		wg.Wait()

		users, err := ts.Store.ListUsers(ctx, &store.FindUser{})
		require.NoError(t, err)
		require.Len(t, users, 1, "the instance keeps exactly one account")
		require.Equal(t, store.RoleAdmin, users[0].Role)
	})

	t.Run("UpdateUser state requires admin", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		user, err := ts.CreateRegularUser(ctx, "state-user")
		require.NoError(t, err)
		userCtx := ts.CreateUserContext(ctx, user.ID)
		_, err = ts.Service.UpdateUser(userCtx, &apipb.UpdateUserRequest{
			User: &apipb.User{
				Name:  api.BuildUserName(user.Username),
				State: apipb.State_ARCHIVED,
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state"}},
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "permission denied")

		admin, err := ts.CreateHostUser(ctx, "state-admin")
		require.NoError(t, err)
		adminCtx := ts.CreateUserContext(ctx, admin.ID)
		updated, err := ts.Service.UpdateUser(adminCtx, &apipb.UpdateUserRequest{
			User: &apipb.User{
				Name:  api.BuildUserName(user.Username),
				State: apipb.State_ARCHIVED,
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state"}},
		})
		require.NoError(t, err)
		require.Equal(t, apipb.State_ARCHIVED, updated.State)
	})

	t.Run("archived user context is rejected", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		user, err := ts.CreateRegularUser(ctx, "archived-access-user")
		require.NoError(t, err)
		userCtx := ts.CreateUserContext(ctx, user.ID)
		archived := store.Archived
		_, err = ts.Store.UpdateUser(ctx, &store.UpdateUser{
			ID:        user.ID,
			RowStatus: &archived,
		})
		require.NoError(t, err)

		_, err = ts.Service.GetCurrentUser(userCtx, &apipb.GetCurrentUserRequest{})
		require.Error(t, err)

		_, err = ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{
			Memo: &apipb.Memo{
				Content: "should not be created",
			},
		})
		require.Error(t, err)

		_, err = ts.Service.UpdateUser(userCtx, &apipb.UpdateUserRequest{
			User: &apipb.User{
				Name:  api.BuildUserName(user.Username),
				State: apipb.State_NORMAL,
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state"}},
		})
		require.Error(t, err)
	})
}
