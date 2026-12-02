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
//
// The Engine interface is the seam between the application and the thing that
// computes memory. The built-in engine (core/memory/engine) reads and writes
// this database directly. An optional external engine (core/memory/hindsight)
// implements the same retain/recall/reflect operations and is selected only by
// MEMOS_MEMORY_ENGINE=hindsight; its calls still travel through the provider
// gateway, its credentials still come from the environment, and a failure
// falls back to the local index instead of taking search down.
package memory
