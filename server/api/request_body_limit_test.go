package api

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Only procedures that carry file bytes inline keep the large body cap; every
// other request is bounded by the general cap so buffered bodies cannot be
// used to exhaust memory.
func TestRequestBodyLimitPerProcedure(t *testing.T) {
	require.EqualValues(t, uploadRequestLimit, requestBodyLimit(attachmentUploadProcedure))
	require.EqualValues(t, uploadRequestLimit, requestBodyLimit(importMemosProcedure))
	require.EqualValues(t, MaxAPIRequestBytes, requestBodyLimit("/memos.api.AttachmentService/CreateAttachment"))

	// A memory bundle arrives base64-encoded, so its request cap has to stay
	// above the decoded limit or the handler's own bound is unreachable.
	require.EqualValues(t, maxMemoryImportRequestBytes, requestBodyLimit(memoryImportProcedure))
	require.Greater(t, int64(maxMemoryImportRequestBytes), int64(maxMemoryImportBytes)*4/3)
	require.Less(t, int64(maxMemoryImportRequestBytes), int64(MaxAPIRequestBytes))
	for _, procedure := range []string{
		"/memos.api.AuthService/SignIn",
		"/memos.api.UserService/CreateUser",
		"/memos.api.MemoService/CreateMemo",
		"/memos.api.MemoService/ListMemos",
	} {
		require.EqualValues(t, maxGeneralRequestBytes, requestBodyLimit(procedure), procedure)
	}
	require.Less(t, int64(maxGeneralRequestBytes), int64(MaxAPIRequestBytes))
}
