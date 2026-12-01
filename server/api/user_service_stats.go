package api

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

func (s *APIService) listUsersByID(ctx context.Context, userIDs []int32) (map[int32]*store.User, error) {
	if len(userIDs) == 0 {
		return map[int32]*store.User{}, nil
	}

	uniqueUserIDs := make([]int32, 0, len(userIDs))
	seenUserIDs := make(map[int32]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if _, seen := seenUserIDs[userID]; seen {
			continue
		}
		seenUserIDs[userID] = struct{}{}
		uniqueUserIDs = append(uniqueUserIDs, userID)
	}

	users, err := s.Store.ListUsers(ctx, &store.FindUser{IDList: uniqueUserIDs})
	if err != nil {
		return nil, err
	}

	usersByID := make(map[int32]*store.User, len(users))
	for _, user := range users {
		usersByID[user.ID] = user
	}
	return usersByID, nil
}

func (s *APIService) listUsernamesByID(ctx context.Context, userIDs []int32) (map[int32]string, error) {
	usersByID, err := s.listUsersByID(ctx, userIDs)
	if err != nil {
		return nil, err
	}

	usernamesByID := make(map[int32]string, len(usersByID))
	for _, user := range usersByID {
		usernamesByID[user.ID] = user.Username
	}
	return usernamesByID, nil
}

func (s *APIService) ListUserStats(ctx context.Context, request *apipb.ListUserStatsRequest) (*apipb.ListUserStatsResponse, error) {
	// users/- lists every user; users/{user} narrows the list to one creator.
	var creatorID *int32
	if request.Parent != BuildUserName("-") {
		user, err := ResolveUserByName(ctx, s.Store, request.Parent)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid parent: %v", err)
		}
		if user == nil {
			return nil, status.Errorf(codes.NotFound, "user not found")
		}
		creatorID = &user.ID
	}

	rowStatus := convertStateToStore(request.State)
	memoFind := &store.FindMemo{
		CreatorID:      creatorID,
		ExcludeContent: true,
		RowStatus:      &rowStatus,
	}

	accessScope, currentUser, err := s.resolveMemoAccessScope(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "%v", err)
	}

	if request.Filter != "" {
		if err := s.validateMemoFilterForUser(ctx, request.Filter, currentUser); err != nil {
			return nil, err
		}
		memoFind.Filters = append(memoFind.Filters, request.Filter)
	}

	if request.State == apipb.State_ARCHIVED {
		// Archived memos are only visible to their creator.
		if currentUser == nil || (creatorID != nil && *creatorID != currentUser.ID) {
			return &apipb.ListUserStatsResponse{}, nil
		}
		memoFind.CreatorID = &currentUser.ID
	}
	memoFind.Access = accessScope

	userMemoStatMap := make(map[int32]*apipb.UserStats)
	statsAccumulator, err := s.Store.ListMemoStats(ctx, memoFind)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list memo stats: %v", err)
	}
	userIDs := make([]int32, 0)
	for _, stats := range statsAccumulator.List() {
		userMemoStatMap[stats.CreatorID] = userStatsFromMemoStats(stats)
		userIDs = append(userIDs, stats.CreatorID)
	}

	userMemoStats := []*apipb.UserStats{}
	usernamesByID, err := s.listUsernamesByID(ctx, userIDs)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list users: %v", err)
	}
	for userID, userMemoStat := range userMemoStatMap {
		username, ok := usernamesByID[userID]
		if !ok {
			return nil, status.Errorf(codes.Internal, "failed to resolve user stats name")
		}
		userMemoStat.Name = fmt.Sprintf("%s/stats", BuildUserName(username))
		userMemoStats = append(userMemoStats, userMemoStat)
	}

	response := &apipb.ListUserStatsResponse{
		UserStats: userMemoStats,
	}
	return response, nil
}

func (s *APIService) GetUserStats(ctx context.Context, request *apipb.GetUserStatsRequest) (*apipb.UserStats, error) {
	user, err := ResolveUserByName(ctx, s.Store, request.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid user name: %v", err)
	}
	if user == nil {
		return nil, status.Errorf(codes.NotFound, "user not found")
	}
	userID := user.ID

	accessScope, currentUser, err := s.resolveMemoAccessScope(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "%v", err)
	}

	normalStatus := store.Normal
	memoFind := &store.FindMemo{
		CreatorID:      &userID,
		ExcludeContent: true,
		RowStatus:      &normalStatus,
	}

	if request.Filter != "" {
		if err := s.validateMemoFilterForUser(ctx, request.Filter, currentUser); err != nil {
			return nil, err
		}
		memoFind.Filters = append(memoFind.Filters, request.Filter)
	}

	memoFind.Access = accessScope

	statsAccumulator, err := s.Store.ListMemoStats(ctx, memoFind)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list memo stats: %v", err)
	}
	stats := statsAccumulator.List()
	var memoStats *store.MemoStats
	if len(stats) > 0 {
		memoStats = stats[0]
	} else {
		memoStats = &store.MemoStats{TagCounts: map[string]int32{}}
	}
	userStats := userStatsFromMemoStats(memoStats)
	userStats.Name = fmt.Sprintf("%s/stats", BuildUserName(user.Username))

	if currentUser != nil && currentUser.ID == userID {
		size, err := s.Store.GetAttachmentStorageUsage(ctx, userID)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to get attachment storage usage: %v", err)
		}
		userStats.AttachmentStorageBytes = &size
	}

	return userStats, nil
}

// userStatsFromMemoStats converts an aggregate into the public stats message.
func userStatsFromMemoStats(stats *store.MemoStats) *apipb.UserStats {
	createdTimestamps := make([]*timestamppb.Timestamp, 0, len(stats.CreatedTs))
	updatedTimestamps := make([]*timestamppb.Timestamp, 0, len(stats.UpdatedTs))
	for _, timestamp := range stats.CreatedTs {
		createdTimestamps = append(createdTimestamps, timestamppb.New(time.Unix(timestamp, 0)))
	}
	for _, timestamp := range stats.UpdatedTs {
		updatedTimestamps = append(updatedTimestamps, timestamppb.New(time.Unix(timestamp, 0)))
	}
	pinnedMemos := make([]string, 0, len(stats.PinnedUIDs))
	for _, uid := range stats.PinnedUIDs {
		pinnedMemos = append(pinnedMemos, MemoNamePrefix+uid)
	}
	return &apipb.UserStats{
		MemoCreatedTimestamps: createdTimestamps,
		MemoUpdatedTimestamps: updatedTimestamps,
		TagCounts:             stats.TagCounts,
		PinnedMemos:           pinnedMemos,
		TotalMemoCount:        stats.MemoCount,
		MemoTypeStats: &apipb.UserStats_MemoTypeStats{
			LinkCount: stats.LinkCount,
			CodeCount: stats.CodeCount,
			TodoCount: stats.TodoCount,
			UndoCount: stats.UndoCount,
		},
	}
}
