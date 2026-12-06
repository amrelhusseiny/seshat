package test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

func TestUserServiceUniqueEmail(t *testing.T) {
	ctx := context.Background()

	t.Run("first user setup stores the canonical form", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		_, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
			User: &apipb.User{Username: "owner", Email: " Owner@Example.COM ", Password: "password123"},
		})
		require.NoError(t, err)

		owner, err := ts.Store.GetUser(ctx, &store.FindUser{Username: func() *string { s := "owner"; return &s }()})
		require.NoError(t, err)
		require.Equal(t, store.RoleAdmin, owner.Role)
		require.Equal(t, "owner@example.com", owner.Email)
	})

	t.Run("first user setup rejects a malformed address", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		for _, email := range []string{"not-an-address", "Bob <bob@example.com>", "bob@example.com@example.com"} {
			_, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
				User: &apipb.User{Username: "owner", Email: email, Password: "password123"},
			})
			require.Equal(t, codes.InvalidArgument, status.Code(err), "email %q", email)
		}
	})

	t.Run("first user setup accepts a dotless domain", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		_, err := ts.Service.CreateUser(ctx, &apipb.CreateUserRequest{
			User: &apipb.User{Username: "owner", Email: "owner@example", Password: "password123"},
		})
		require.NoError(t, err)
	})

	t.Run("UpdateUser enforces uniqueness and clears with an empty value", func(t *testing.T) {
		ts := NewTestService(t)
		defer ts.Cleanup()

		holder, err := ts.CreateRegularUser(ctx, "holder")
		require.NoError(t, err)
		mover, err := ts.CreateRegularUser(ctx, "mover")
		require.NoError(t, err)
		moverCtx := ts.CreateUserContext(ctx, mover.ID)

		update := func(email string) (*apipb.User, error) {
			return ts.Service.UpdateUser(moverCtx, &apipb.UpdateUserRequest{
				User:       &apipb.User{Name: "users/mover", Email: email},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"email"}},
			})
		}

		_, err = update("HOLDER@example.com")
		require.Equal(t, codes.AlreadyExists, status.Code(err))

		_, err = update("mover <mover@example.com>")
		require.Equal(t, codes.InvalidArgument, status.Code(err))

		updated, err := update(" Mover.New@Example.com ")
		require.NoError(t, err)
		require.Equal(t, "mover.new@example.com", updated.Email)

		cleared, err := update("")
		require.NoError(t, err)
		require.Equal(t, "", cleared.Email)

		// The holder's address was never touched by any of the above.
		reloaded, err := ts.Store.GetUser(ctx, &store.FindUser{ID: &holder.ID})
		require.NoError(t, err)
		require.Equal(t, "holder@example.com", reloaded.Email)
	})
}
