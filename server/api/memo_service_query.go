package api

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

// memoPageCursor encodes the sort key of the last memo on a page. The prefix
// records which time field the ordering used, so a token reused with another
// sort is rejected instead of silently skipping rows.
func memoPageCursor(memo *store.Memo, orderByUpdatedTs bool) string {
	if orderByUpdatedTs {
		return fmt.Sprintf("updated:%d:%d", memo.UpdatedTs, memo.ID)
	}
	return fmt.Sprintf("created:%d:%d", memo.CreatedTs, memo.ID)
}

// parseMemoPageCursor decodes a cursor produced by memoPageCursor.
func parseMemoPageCursor(cursor string, orderByUpdatedTs bool) (int64, int32, error) {
	parts := strings.Split(cursor, ":")
	if len(parts) != 3 {
		return 0, 0, errors.New("malformed cursor")
	}
	wanted := "created"
	if orderByUpdatedTs {
		wanted = "updated"
	}
	if parts[0] != wanted {
		return 0, 0, errors.Errorf("cursor orders by %q, but the request orders by %q", parts[0], wanted)
	}
	timestamp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return 0, 0, errors.Wrap(err, "malformed cursor timestamp")
	}
	id, err := strconv.ParseInt(parts[2], 10, 32)
	if err != nil {
		return 0, 0, errors.Wrap(err, "malformed cursor id")
	}
	if id <= 0 {
		return 0, 0, errors.New("malformed cursor id")
	}
	return timestamp, int32(id), nil
}

func (*APIService) parseMemoOrderBy(orderBy string, memoFind *store.FindMemo) error {
	if strings.TrimSpace(orderBy) == "" {
		return errors.New("empty order_by")
	}

	// Split by comma to support multiple sort fields per AIP-132.
	fields := strings.Split(orderBy, ",")

	// Track if we've seen pinned field.
	hasPinned := false
	hasExplicitTimeField := false

	for _, field := range fields {
		parts := strings.Fields(strings.TrimSpace(field))
		if len(parts) == 0 {
			continue
		}

		fieldName := parts[0]
		fieldDirection := "desc" // default per AIP-132 (we use desc as default for time fields)
		if len(parts) > 1 {
			fieldDirection = strings.ToLower(parts[1])
			if fieldDirection != "asc" && fieldDirection != "desc" {
				return errors.Errorf("invalid order direction: %s, must be 'asc' or 'desc'", parts[1])
			}
		}

		switch fieldName {
		case "pinned":
			hasPinned = true
			memoFind.OrderByPinned = true
			// Note: pinned is always DESC (true first) regardless of direction specified.
		case "create_time", "name":
			// Only set if this is the first time field we encounter.
			if !hasExplicitTimeField {
				memoFind.OrderByTimeAsc = fieldDirection == "asc"
			}
			hasExplicitTimeField = true
		case "update_time":
			// Only set if this is the first time field we encounter.
			if !hasExplicitTimeField {
				memoFind.OrderByUpdatedTs = true
				memoFind.OrderByTimeAsc = fieldDirection == "asc"
			}
			hasExplicitTimeField = true
		default:
			return errors.Errorf("unsupported order field: %s, supported fields are: pinned, create_time, update_time, name", fieldName)
		}
	}

	// If only pinned was specified, still need to set a default time ordering.
	if hasPinned && !memoFind.OrderByUpdatedTs && len(fields) == 1 {
		memoFind.OrderByTimeAsc = false // default to desc
	}

	return nil
}
