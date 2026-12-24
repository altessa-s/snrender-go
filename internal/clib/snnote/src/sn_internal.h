/* Copyright 2026 ALTESSA SOLUTIONS INC.
 * Use of this source code is governed by an MIT-style license that can be
 * found in the LICENSE file. */

#ifndef SN_INTERNAL_H
#define SN_INTERNAL_H
#include <errno.h>
#include <limits.h>
#include <math.h>
#include <setjmp.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "snnote/snnote.h"
/* Block of arena storage; defined in sn_support.c. */
typedef struct sn_chunk sn_chunk;
/* Thread-local work meter bounding one parse; exceeding it jumps to escape. */
typedef struct sn_work_meter {
  /* Work units charged so far and the ceiling. */
  size_t used, limit;
  /* Return point for aborting the parse when the ceiling is reached. */
  jmp_buf escape;
  /* Ledger of every live arena chunk, freed together when the parse aborts. */
  sn_chunk* chunks;
  /* Parse owner allocation released with the chunks on abort. */
  void* owner;
} sn_work_meter;
/* Meter of the parse running on this thread, or null outside a parse. */
extern _Thread_local sn_work_meter* sn_meter;
/* Hot scanners bind the meter once. Keep every charge in meter storage and
 * check before incrementing, with the same per-step granularity as sn_work.
 * A cached binding is local to a scanner, never carried into a host callback.
 */
static inline void sn_work_on(sn_work_meter* meter, size_t bytes) {
  if (!meter) return;
  if (bytes > meter->limit - meter->used) longjmp(meter->escape, 1);

  meter->used += bytes;
}
/* Charge bytes of work to the current thread's meter. */
void sn_work(size_t bytes);
/* Drop the meter's chunk ledger, freeing the chunks and owner when discarding.
 */
void sn_work_release(sn_work_meter* meter, bool discard);
/* memmove that charges its length. */
void* sn_work_memmove(void* out, const void* input, size_t size);
/* memcpy that charges its length. */
void* sn_work_memcpy(void* out, const void* input, size_t size);
/* memset that charges its length. */
void* sn_work_memset(void* out, int value, size_t size);
/* memcmp that charges its length. */
int sn_work_memcmp(const void* a, const void* b, size_t size);
/* Metered in-place heapsort of count elements, using the given comparator. */
void sn_work_sort(void* base, size_t count, size_t width,
                  int (*compare)(const void*, const void*));
/* Live storage accounting shared by a parse's arenas. */
typedef struct sn_budget {
  /* Allowed, current and highest heap bytes held by arena chunks. */
  size_t limit, live, peak;
  /* Set when an allocation was refused for exceeding limit. */
  bool exceeded;
} sn_budget;
/* Kinds of decoded value stored in the arena cache, together with a file offset
 * and context they identify one interpretation. */
typedef enum sn_cache_kind : int {
  /* Decoded metadata block. */
  SN_CACHE_METADATA = 1,
  /* Parsed page. */
  SN_CACHE_PAGE = 2,
  /* Decoded recognition block. */
  SN_CACHE_RECOGNITION = 3,
  /* Decoded stroke block. */
  SN_CACHE_STROKES = 4,
  /* Decoded title annotation. */
  SN_CACHE_TITLE = 5,
  /* Decoded keyword annotation. */
  SN_CACHE_KEYWORD = 6,
  /* Decoded link annotation. */
  SN_CACHE_LINK = 7,
  /* Bitmap payload classified by its signature. */
  SN_CACHE_BITMAP = 8,
  /* Trimmed text read from a keyword text block. */
  SN_CACHE_TEXT = 9,
  /* Decoded layer descriptor. */
  SN_CACHE_LAYER = 10,
  /* Sheet size inferred for a page block. */
  SN_CACHE_SHEET = 11,
  /* Marker for an annotation block already found unreadable. */
  SN_CACHE_INVALID = 12,
  /* Whether run-length data fills a given pixel count. */
  SN_CACHE_COVERAGE = 13,
  /* Bitmap with a protocol override applied. */
  SN_CACHE_BITMAP_VIEW = 14,
  /* Sorted fixed-field view of a metadata block. */
  SN_CACHE_FIELDS = 15,
  /* Interned protocol name identifier. */
  SN_CACHE_PROTOCOL = 16,
} sn_cache_kind;
/* AVL node of the decode cache; defined in sn_support.c. */
typedef struct sn_cache sn_cache;
/* Bump allocator and decode cache for one parse or one scratch scope. */
typedef struct sn_arena {
  /* Newest chunk, where allocation continues. */
  sn_chunk* head;
  /* Sticky flag set when any allocation fails or exceeds the budget. */
  bool failed;
  /* Shared storage accounting, or null for unlimited. */
  sn_budget* budget;
  /* Root of the decode cache. */
  sn_cache* cache;
  /* Entries in the cache and protocol names interned so far. */
  size_t cache_count, protocol_count;
  /* Start of the owned copy of the file, or null for standalone decoders. */
  const uint8_t* file_base;
  /* Length of that copy. */
  size_t file_size;
} sn_arena;
/* Look up a cached value by file offset, kind and context; null when absent. */
void* sn_cached(sn_arena* arena, size_t key, size_t kind, size_t context);
/* Cache a copy of value under the given offset, kind and context. */
void sn_cache_put(sn_arena* arena, size_t key, size_t kind, size_t context,
                  const void* value, size_t size);
/* Cache key for a slice inside the owned file, or SIZE_MAX when outside it. */
size_t sn_offset(const sn_arena* arena, const uint8_t* data);
/* Intern a protocol name and return its identifier, or SIZE_MAX when too long.
 */
size_t sn_protocol(sn_arena* arena, sn_string protocol);
/* Sorted first-occurrence view of the fixed parser fields of a metadata block.
 */
sn_metadata sn_fields(sn_arena* arena, size_t offset, sn_metadata metadata);
/* Value of a key in a sn_fields view, or the absent string. */
sn_string sn_field_value(sn_metadata fields, const char* key);
/* Integer value of a key in a sn_fields view, or fallback. */
int64_t sn_field_number(sn_metadata fields, const char* key, int64_t fallback);
/* Free a scratch arena and carry its failure flag to its parent. */
void sn_scratch_free(sn_arena* arena, sn_arena* scratch);
/* Allocate zeroed count * width bytes from the arena; null once it has failed.
 */
void* sn_alloc(sn_arena* arena, size_t count, size_t width);
/* Free every chunk of the arena and reset it. */
void sn_arena_free(sn_arena* arena);
/* Copy bytes into the arena as NUL-terminated UTF-8, replacing invalid
 * sequences with U+FFFD. */
sn_string sn_text(sn_arena* arena, const uint8_t* input, size_t count);
/* Whether a string matches a C literal exactly. */
bool sn_equal(sn_string text, const char* c);
/* Map the empty, none and zero sentinels to the absent string. */
sn_string sn_unset(sn_string text);
/* Slice of text without surrounding format whitespace, and optionally newlines.
 */
sn_string sn_trim(sn_string text, bool newlines);
/* Take the next sep-delimited part of rest into part and advance rest past
 * the separator. An empty text yields one empty part; false once the last part
 * has been taken. */
bool sn_split_next(sn_string* rest, char sep, sn_string* part);
/* Number of parts sn_split_next yields for text: one more than its
 * separators. */
size_t sn_split_count(sn_string text, char sep);
/* Parse a decimal number into a correctly rounded double. */
bool sn_double(sn_string text, double* out);
/* Parse a signed decimal integer; false on overflow or stray characters. */
bool sn_integer(sn_string text, int64_t* out);
/* Fill err with a bitmap-context message for status and return status. */
sn_status sn_error_set(sn_error* error, sn_status text, int64_t value);
/* Fill err with a message naming detail and return status. */
sn_status sn_error_at(sn_error* error, sn_status status, int64_t value,
                      const char* detail);
/* Cursor over a byte slice; reads past the end set bad instead of failing. */
typedef struct sn_reader {
  /* Start of the slice. */
  const uint8_t* data;
  /* Slice length and the next read offset. */
  size_t size, pos;
  /* Set once a read ran past the end or a count was impossible. */
  bool bad;
} sn_reader;
/* Read a little-endian 32-bit word. */
uint32_t sn_u32(sn_reader* reader);
/* Read a little-endian 16-bit word. */
uint16_t sn_u16(sn_reader* reader);
/* Read a little-endian 32-bit float. */
float sn_f32(sn_reader* reader);
/* Claim count bytes from the reader and return them. */
sn_bytes sn_take(sn_reader* reader, size_t count);
/* Read an array count and check that count * stride fits in what remains. */
size_t sn_count(sn_reader* reader, size_t stride);
/* Tell a missing length field from a length that claims bytes past the file. */
sn_status sn_block_status(sn_bytes file, int64_t address);
/* Resolve the length-prefixed block at address; zero gives an empty block. */
bool sn_block(sn_bytes file, int64_t address, sn_bytes* out);
/* Parse the <KEY:value> tags of a block into metadata in file order. */
sn_metadata sn_metadata_read(sn_arena* arena, sn_bytes bytes);
/* Read and cache the metadata block at address in the file. */
bool sn_metadata_at(sn_arena* arena, sn_bytes file, int64_t address,
                    sn_metadata* out);
/* First value for key, or the absent string. */
sn_string sn_value(sn_metadata metadata, const char* key);
/* First value for key parsed as an integer, or fallback. */
int64_t sn_number(sn_metadata metadata, const char* key, int64_t fallback);
/* Decode base64 into the arena; stored selects the stricter block filtering. */
bool sn_base64(sn_arena* arena, sn_bytes input, bool stored, sn_bytes* out);
/* Expand a raw LZ4 block to the declared length into the arena. */
bool sn_lz4(sn_arena* arena, sn_bytes input, size_t expanded, sn_bytes* out);
/* Outcome of expanding RATTA_RLE data against an expected pixel count. */
typedef enum sn_rle_result : int {
  /* Runs ended before filling the expected length. */
  SN_RLE_UNDERSHOOT = -1,
  /* Runs filled the expected length exactly. */
  SN_RLE_COMPLETE = 0,
  /* Runs exceeded the expected length. */
  SN_RLE_OVERSHOOT = 1
} sn_rle_result;
/* Pixels in the full block that a block-marker run expands to. */
constexpr size_t SN_RLE_BLOCK_SIZE = 0x4000;
/* Smaller block size of the blank-template fallback. */
constexpr size_t SN_RLE_BLANK_BLOCK_SIZE = 0x400;
/* Expand RATTA_RLE bytes into output, or only measure when output is null. */
sn_rle_result sn_rle(sn_bytes bytes, size_t total, size_t block,
                     uint8_t* output);
/* Whether RLE bytes fill exactly total pixels with the ordinary block size. */
bool sn_fits(sn_bytes bytes, size_t total);
/* Classify a payload as RLE, PNG or JPEG by its signature and protocol name. */
sn_bitmap sn_bitmap_make(sn_bytes bytes, sn_string protocol);
/* Classify and cache a bitmap payload, applying a protocol override. */
const sn_bitmap* sn_bitmap_decode(sn_arena* arena, sn_bytes bytes,
                                  sn_string protocol);
/* Resolve an optional bitmap block named by a metadata key. */
bool sn_bitmap_at(sn_arena* arena, sn_bytes file, sn_metadata metadata,
                  const char* key, const char* protocol, const sn_bitmap** out);
/* Map an equipment name or numeric machine code to an enum value. */
sn_equipment sn_equipment_of(sn_string text);
/* Sheet size for an equipment name or machine code. */
sn_size sn_sheet(sn_string text);
/* Known sheet sizes in pixels, portrait. */
extern const sn_size sn_sheets[2];
/* Number of entries in sn_sheets. */
constexpr size_t SN_SHEET_COUNT = 2;

#ifdef SNNOTE_TESTING
/* Log bindings allocated by this thread. */
size_t sn_test_log_allocations(void);
/* Let count allocations succeed, then fail exactly one. */
void sn_test_alloc_fail_after(size_t count);
/* Whether the injected allocation failure has fired. */
bool sn_test_alloc_did_fail(void);
/* Peak live arena bytes. */
size_t sn_test_arena_peak(void);
/* Reset the arena peak. */
void sn_test_peak_reset(void);
/* Zero the decode and probe counters. */
void sn_test_work_reset(void);
/* Work used by the last finished parse. */
size_t sn_test_work_used(void);
/* Work ceiling of the last finished parse. */
size_t sn_test_work_limit(void);
/* Record a meter's totals for the accessors above. */
void sn_test_work_finish(const sn_work_meter* meter);
/* Cache nodes compared since the last reset. */
size_t sn_test_cache_probes(void);
/* Decoder entries since the last reset. */
size_t sn_test_decodes(void);
/* Decoder entries for one cache kind. */
size_t sn_test_kind_decodes(sn_cache_kind kind);
/* Record that a decoder is about to run, flagging repeats of a cached tuple. */
void sn_decode_begin(sn_arena* arena, size_t key, sn_cache_kind kind,
                     size_t context);
/* Decoder entries that repeated a completed cache tuple. */
size_t sn_test_duplicate_decodes(void);
/* Verify the cache is a balanced, ordered AVL tree with the counted entries. */
bool sn_test_cache_walk(sn_arena* arena);
/* Metadata key comparisons since the last reset. */
extern _Thread_local size_t sn_test_metadata_comparisons;
/* Big-integer limb operations since the last reset. */
size_t sn_test_decimal_operations(void);
/* Reset the limb operation counter. */
void sn_test_decimal_reset(void);
/* Parse a double with the exact big-integer path forced. */
bool sn_test_double_fallback(sn_string text, double* out);
#else
/* No-op in builds without the test hooks. */
static inline void sn_decode_begin(sn_arena* arena, size_t key,
                                   sn_cache_kind kind, size_t context) {
  (void)arena;
  (void)key;
  (void)kind;
  (void)context;
}
#endif
/* Whether a declared count of width-byte elements fits the storage budget. */
bool sn_declared_fits(const sn_arena* arena, size_t count, size_t width);
/* calloc with the test allocation-failure hook. */
void* sn_calloc(size_t count, size_t width);
/* Format and deliver a diagnostic line to the installed sink, if any. */
#if defined(__has_attribute)
#if __has_attribute(format)
__attribute__((format(printf, 2, 3)))
#endif
#endif
void sn_log_writef(sn_log_level level, const char* format, ...);
/* Whether a log sink is installed. */
bool sn_log_wanted(void);
/* Derive kind, role, status and category from a stroke's raw codes. */
void sn_classify(sn_stroke* text);
/* Decode a stroke block into a page. */
void sn_strokes(sn_arena* arena, sn_bytes bytes, sn_page* page);
/* Build the drawn-stroke and text-box views of a page. */
void sn_derived(sn_arena* arena, sn_page* page);
/* Parse four comma-separated numbers into a rectangle. */
bool sn_rect_parse(sn_string text, sn_rect* out);
/* Read the notebook's title, keyword, link and related footer annotations. */
void sn_annotations(sn_arena* arena, sn_bytes file, sn_notebook* count,
                    sn_metadata header);
/* Kinds of JSON value. Children form a sibling list; nesting is bounded
 * independently of document breadth. */
typedef enum sn_json_kind : int {
  /* The null literal. */
  SN_JNULL,
  /* A true or false literal. */
  SN_JBOOL,
  /* A number, kept as its text. */
  SN_JNUMBER,
  /* A string. */
  SN_JSTRING,
  /* An array; elements are children. */
  SN_JARRAY,
  /* An object; members are children carrying keys. */
  SN_JOBJECT
} sn_json_kind;
/* JSON value node; children form a sibling list. */
typedef struct sn_json {
  /* Kind of value. */
  sn_json_kind kind;
  /* Member key when inside an object, and the text of a string or number. */
  sn_string key, string;
  /* Value of a boolean. */
  bool boolean;
  /* First child of an array or object. */
  struct sn_json* child;
  /* Next sibling. */
  struct sn_json* next;
  /* Number of children, and the node's position among its siblings. */
  size_t count, order;
} sn_json;
/* Parse a JSON document into the arena; null when malformed. */
sn_json* sn_json_read(sn_arena* arena, sn_bytes bytes);
/* First member of an object with the given key, or null. */
const sn_json* sn_json_get(const sn_json* node, const char* key);
/* Read the layer table text into the page's layers. */
void sn_layer_table(sn_arena* arena, sn_string text, sn_page* page);
/* Decode a recognition block into text elements; null when unreadable. */
const sn_recognition* sn_recognition_read(sn_arena* arena, sn_bytes bytes);
/* Read the highlight block into the notebook. */
void sn_highlights(sn_arena* arena, sn_bytes bytes, sn_notebook* count);
#endif
