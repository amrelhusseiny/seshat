package api

import (
	"context"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memopayload"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// writePersonalRecordMemo writes the memo behind a task or a calendar event.
// The task and event services never write their own rows: they render the memo
// content and let derivePersonalRecord update the index from it, which keeps
// the memo the only source of truth.
func (s *APIService) writePersonalRecordMemo(ctx context.Context, user *store.User, uid, content string, createdTs, updatedTs int64) error {
	existing, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &uid})
	if err != nil {
		return errors.Wrap(err, "failed to look up the memo")
	}
	if existing == nil {
		memo := &store.Memo{
			UID:        uid,
			CreatorID:  user.ID,
			Content:    content,
			Visibility: store.Private,
			CreatedTs:  createdTs,
			UpdatedTs:  updatedTs,
		}
		if err := memopayload.RebuildMemoPayload(ctx, memo, s.MarkdownService); err != nil {
			return errors.Wrap(err, "failed to build the memo payload")
		}
		return s.createMemoWithMutation(ctx, user, memo, nil, nil, nil, nil)
	}
	if existing.CreatorID != user.ID {
		return errors.New("the memo behind this record belongs to another user")
	}
	next := *existing
	next.Content = content
	if err := memopayload.RebuildMemoPayload(ctx, &next, s.MarkdownService); err != nil {
		return errors.Wrap(err, "failed to build the memo payload")
	}
	update := &store.UpdateMemo{ID: existing.ID, Content: &next.Content, Payload: next.Payload, UpdatedTs: &updatedTs}
	return s.applyMemoMutation(ctx, existing, nil, update, nil, nil)
}

// deletePersonalRecordMemo deletes the memo behind a task or event, so deleting
// a record removes it from the timeline, search and the archive exactly as
// deleting the memo removes the record. It reports whether a memo existed.
func (s *APIService) deletePersonalRecordMemo(ctx context.Context, uid string, creatorID int32) (bool, error) {
	memo, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &uid, CreatorID: &creatorID})
	if err != nil {
		return false, errors.Wrap(err, "failed to look up the memo")
	}
	if memo == nil {
		return false, nil
	}
	if _, err := s.DeleteMemo(ctx, &apipb.DeleteMemoRequest{Name: "memos/" + uid}); err != nil {
		return true, err
	}
	return true, nil
}
