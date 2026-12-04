package api

import (
	"context"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/usememos/memos/core/memoexport"
	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/bundle"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

// archiveQueryChunk bounds the number of IDs placed in one IN clause.
const archiveQueryChunk = 500

// memoExportData gathers everything one user's archive needs before any
// entry is written, so the manifest can carry accurate counts.
type memoExportData struct {
	memos            []*store.Memo
	attachmentsByID  map[int32][]*store.Attachment
	relatedIDsByID   map[int32][]int32
	reactionsByID    map[int32][]*store.Reaction
	spacesByID       map[int32]*store.Space
	memoUIDs         map[int32]string
	usernames        map[int32]string
	attachmentsCount int
}

// WriteMemoExport writes a Memos export file holding every memo the user
// created, including comments and archived memos, and the attachments linked
// to them. Nothing another user created is included. exportTime is recorded
// in the manifest; callers name the download after the same instant. Every
// memo row the archive needs is loaded before the first byte is written, so a
// failure loading them surfaces before the response is committed. Attachment
// content is read while writing; a failure there truncates the archive.
//
// Options can narrow the archive to a selection of UIDs or a filter
// expression. A selection still uses the canonical layout and remains a valid
// Memos export, but it carries no derived memory bundle.
//
// When the memory subsystem is enabled, a whole-account archive also carries
// the user's portable memory bundle after the canonical records. Memory is
// derived; its absence never makes the archive invalid.
func (s *APIService) WriteMemoExport(ctx context.Context, user *store.User, w io.Writer, exportTime time.Time, options ...memoexport.ExportOptions) error {
	if user == nil {
		return errors.New("user is required")
	}
	opts := memoexport.ExportOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	export, err := s.loadMemoExportData(ctx, user, opts)
	if err != nil {
		return err
	}

	var memoryBundle *bundle.Bundle
	// A selection is a slice of the account, while the memory bundle is
	// derived from every memo. Attaching it would contradict the selection and
	// make the "small" archive large again, so a selection carries canonical
	// records only. Memory is rebuildable from those records.
	if s.Memory != nil && !opts.SelectsSubset() {
		memoryBundle, err = s.Memory.ExportBundle(ctx, memory.ExportBundleOptions{
			CreatorID:        user.ID,
			CreatorUsername:  user.Username,
			IncludeVectors:   opts.IncludeMemoryVectors,
			GeneratorName:    "memos",
			GeneratorVersion: s.Profile.Version,
			Now:              exportTime,
		})
		if err != nil {
			return errors.Wrap(err, "failed to export memory")
		}
	}

	exportTime = exportTime.UTC().Truncate(time.Second)
	writer := memoexport.NewWriter(w, exportTime)
	sections := &memoexport.Sections{Canonical: true}
	if memoryBundle != nil {
		sections.DerivedImportant = true
		sections.DerivedRebuildable = opts.IncludeMemoryVectors
	}
	scope := memoexport.Scope{
		Kind: memoexport.ScopeKindUser,
		User: &memoexport.ScopeUser{Username: user.Username, DisplayName: user.Nickname},
	}
	if opts.SelectsSubset() {
		scope.Kind = memoexport.ScopeKindSelection
		scope.Selection = &memoexport.ScopeSelection{Filter: opts.Filter, Memos: len(export.memos)}
	}
	if err := writer.WriteManifest(&memoexport.Manifest{
		Generator:  memoexport.Generator{Name: "memos", Version: s.Profile.Version},
		ExportTime: memoexport.FormatTime(exportTime.Unix()),
		Scope:      scope,
		Counts: &memoexport.Counts{
			Memos:       len(export.memos),
			Attachments: export.countAttachments(opts),
		},
		Sections: sections,
	}); err != nil {
		return err
	}

	for _, memo := range export.memos {
		record, err := s.buildMemoExportRecord(ctx, writer, user, export, memo, opts)
		if err != nil {
			return err
		}
		if err := writer.WriteMemo(record, []byte(memo.Content)); err != nil {
			return err
		}
	}
	if memoryBundle != nil {
		if err := writer.WriteMemoryBundle(memoryBundle); err != nil {
			return err
		}
	}
	return writer.Close()
}

// countAttachments reports attachment bytes the archive will carry. A
// text-only export carries none, even though the records were loaded for the
// canonical pass.
func (e *memoExportData) countAttachments(opts memoexport.ExportOptions) int {
	if opts.ExcludeAttachments {
		return 0
	}
	return e.attachmentsCount
}

func (s *APIService) loadMemoExportData(ctx context.Context, user *store.User, opts memoexport.ExportOptions) (*memoExportData, error) {
	find := &store.FindMemo{CreatorID: &user.ID}
	if len(opts.MemoUIDs) > 0 {
		find.UIDList = opts.MemoUIDs
	}
	if opts.Filter != "" {
		find.Filters = []string{opts.Filter}
	}
	memos, err := s.Store.ListMemos(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list memos")
	}
	export := &memoExportData{
		memos:           memos,
		attachmentsByID: make(map[int32][]*store.Attachment),
		relatedIDsByID:  make(map[int32][]int32),
		reactionsByID:   make(map[int32][]*store.Reaction),
		spacesByID:      make(map[int32]*store.Space),
		memoUIDs:        make(map[int32]string),
		usernames:       map[int32]string{user.ID: user.Username},
	}
	memoIDs := make([]int32, 0, len(memos))
	for _, memo := range memos {
		memoIDs = append(memoIDs, memo.ID)
		export.memoUIDs[memo.ID] = memo.UID
		if memo.SpaceID != nil {
			if _, ok := export.spacesByID[*memo.SpaceID]; !ok {
				space, err := s.Store.GetSpace(ctx, &store.FindSpace{ID: memo.SpaceID})
				if err != nil {
					return nil, errors.Wrap(err, "failed to get space")
				}
				export.spacesByID[*memo.SpaceID] = space
			}
		}
	}

	foreignMemoIDs := make(map[int32]struct{})
	reactorIDs := make(map[int32]struct{})
	relationType := store.MemoRelationReference
	for chunk := range slices.Chunk(memoIDs, archiveQueryChunk) {
		attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{MemoIDList: chunk})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list attachments")
		}
		for _, attachment := range attachments {
			if attachment.MemoID == nil {
				continue
			}
			export.attachmentsByID[*attachment.MemoID] = append(export.attachmentsByID[*attachment.MemoID], attachment)
			if attachment.StorageType != storepb.AttachmentStorageType_EXTERNAL {
				export.attachmentsCount++
			}
		}

		relations, err := s.Store.ListMemoRelations(ctx, &store.FindMemoRelation{SourceMemoIDList: chunk, Type: &relationType})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list memo relations")
		}
		for _, relation := range relations {
			export.relatedIDsByID[relation.MemoID] = append(export.relatedIDsByID[relation.MemoID], relation.RelatedMemoID)
			if _, own := export.memoUIDs[relation.RelatedMemoID]; !own {
				foreignMemoIDs[relation.RelatedMemoID] = struct{}{}
			}
		}

		reactions, err := s.Store.ListReactions(ctx, &store.FindReaction{MemoIDList: chunk})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list reactions")
		}
		for _, reaction := range reactions {
			export.reactionsByID[reaction.MemoID] = append(export.reactionsByID[reaction.MemoID], reaction)
			if reaction.CreatorID != user.ID {
				reactorIDs[reaction.CreatorID] = struct{}{}
			}
		}
	}

	for chunk := range slices.Chunk(slices.Sorted(maps.Keys(foreignMemoIDs)), archiveQueryChunk) {
		related, err := s.Store.ListMemos(ctx, &store.FindMemo{IDList: chunk, ExcludeContent: true})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list related memos")
		}
		for _, memo := range related {
			export.memoUIDs[memo.ID] = memo.UID
		}
	}
	for chunk := range slices.Chunk(slices.Sorted(maps.Keys(reactorIDs)), archiveQueryChunk) {
		users, err := s.Store.ListUsers(ctx, &store.FindUser{IDList: chunk})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list users")
		}
		for _, reactor := range users {
			export.usernames[reactor.ID] = reactor.Username
		}
	}
	return export, nil
}

func (s *APIService) buildMemoExportRecord(ctx context.Context, writer *memoexport.Writer, user *store.User, export *memoExportData, memo *store.Memo, opts memoexport.ExportOptions) (*memoexport.Memo, error) {
	record := &memoexport.Memo{
		UID:        memo.UID,
		Creator:    user.Username,
		CreateTime: memoexport.FormatTime(memo.CreatedTs),
		UpdateTime: memoexport.FormatTime(memo.UpdatedTs),
		State:      string(memo.RowStatus),
		Visibility: memo.Visibility.String(),
		Pinned:     memo.Pinned,
		Tags:       memo.Payload.GetTags(),
	}
	if location := memo.Payload.GetLocation(); location != nil {
		record.Location = &memoexport.Location{
			Placeholder: location.Placeholder,
			Latitude:    location.Latitude,
			Longitude:   location.Longitude,
		}
	}
	if memo.SpaceID != nil {
		if space := export.spacesByID[*memo.SpaceID]; space != nil {
			record.Space = &memoexport.Space{UID: space.UID, Title: space.Title}
		}
	}
	if memo.ParentUID != nil && *memo.ParentUID != "" {
		record.Parent = *memo.ParentUID
	}
	for _, relatedID := range export.relatedIDsByID[memo.ID] {
		uid, ok := export.memoUIDs[relatedID]
		if !ok {
			continue
		}
		record.Relations = append(record.Relations, memoexport.Relation{Type: memoexport.RelationReference, Memo: uid})
	}
	for _, reaction := range export.reactionsByID[memo.ID] {
		username, ok := export.usernames[reaction.CreatorID]
		if !ok {
			continue
		}
		record.Reactions = append(record.Reactions, memoexport.Reaction{
			ReactionType: reaction.ReactionType,
			Creator:      username,
			CreateTime:   memoexport.FormatTime(reaction.CreatedTs),
		})
	}
	if opts.ExcludeAttachments {
		return record, nil
	}
	for _, attachment := range export.attachmentsByID[memo.ID] {
		entry := memoexport.Attachment{
			UID:        attachment.UID,
			Filename:   attachment.Filename,
			Type:       attachment.Type,
			Size:       attachment.Size,
			CreateTime: memoexport.FormatTime(attachment.CreatedTs),
		}
		if metadata := convertMediaMetadataFromStore(attachment.Payload.GetMediaMetadata()); metadata != nil {
			raw, err := protojson.Marshal(metadata)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to encode media metadata of attachment %s", attachment.UID)
			}
			entry.MediaMetadata = raw
		}
		if attachment.StorageType == storepb.AttachmentStorageType_EXTERNAL {
			entry.ExternalLink = attachment.Reference
		} else {
			content, err := s.openAttachmentContent(ctx, attachment)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to read attachment %s", attachment.UID)
			}
			entry.Path = memoexport.AttachmentPath(attachment.UID, attachment.Filename)
			digest, size, err := writer.WriteAttachment(entry.Path, content)
			_ = content.Close()
			if err != nil {
				return nil, err
			}
			entry.SHA256 = digest
			entry.Size = size
		}
		record.Attachments = append(record.Attachments, entry)
	}
	return record, nil
}
