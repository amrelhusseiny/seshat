// Package memory is the application's long-term memory subsystem.
//
// It owns a database of its own, memory.db, beside the Memos database. The
// Memos database stays the authoritative record of what the user wrote;
// memory.db projects those sources, keeps the text that AI processing is
// allowed to see, and records the memories derived from it.
//
// The split is deliberate:
//
//   - A Memos deployment that does not know about memory can still import and
//     export the Memos database, because its schema is untouched.
//   - Losing memory.db loses derived memory, never a memo.
//   - Memory processing never holds a lock on the database the user is writing.
//   - The memory database is a first-class portable artifact: memories,
//     provenance, dreams, proposals and audit survive export and import.
//     Only the index (chunks and, later, embeddings) is rebuildable.
//
// Nothing in this package contacts a provider. Provider calls happen in the
// gateway, behind the job queue, and only for the text this package allows.
package memory
