/* Copyright 2026 ALTESSA SOLUTIONS INC.
 * Use of this source code is governed by an MIT-style license that can be
 * found in the LICENSE file. */
#ifndef SNSPD_TYPES_H
#define SNSPD_TYPES_H
#include <stddef.h>
#include <stdint.h>

#include "snspd/export.h"
#ifdef __cplusplus
extern "C" {
#endif

/* Result of a library call. SPD_OK is zero; every failure is nonzero. */
typedef enum spd_status : int {
  /* The call succeeded. */
  SPD_OK,
  /* A required argument was null. */
  SPD_ERR_INVALID_ARGUMENT,
  /* An allocation failed. */
  SPD_ERR_OUT_OF_MEMORY,
  /* Not an SQLite 3 file this library reads, or strict mode rejected
   * fmt_ver. */
  SPD_ERR_UNSUPPORTED_FORMAT,
  /* The input is too short to hold the SQLite header. */
  SPD_ERR_UNEXPECTED_EOF,
  /* The input is damaged or breaks the format rules. */
  SPD_ERR_MALFORMED,
  /* A configured size, memory or work ceiling was exceeded. */
  SPD_ERR_LIMIT,
} spd_status;
/* Optional failure detail filled by spd_open. */
typedef struct spd_error {
  /* Status code of the failed call. */
  spd_status status;
  /* SQLite result code for engine failures, zero otherwise. */
  int64_t value;
  /* Fixed description, never drawing content or SQLite error text. */
  char message[256];
} spd_error;
/* Read-only string view into the drawing. */
typedef struct spd_string {
  /* Raw bytes, NUL-terminated; length preserves embedded NULs. No UTF-8 repair.
   */
  const char* data;
  /* Length in bytes, excluding the terminating NUL. */
  size_t length;
} spd_string;
/* Read-only byte view into the drawing. */
typedef struct spd_bytes {
  /* First byte, or null when empty. */
  const uint8_t* data;
  /* Number of bytes. */
  size_t size;
} spd_bytes;
/* One key/value row of the config table. */
typedef struct spd_config_entry {
  /* Entry key. */
  spd_string key;
  /* Entry value; text values are stored as bytes. */
  spd_bytes value;
  /* SQLite NULL is distinct from an empty BLOB or TEXT. */
  bool is_null;
  /* True when SQLite stored the value as TEXT, false for a BLOB. */
  bool is_text;
} spd_config_entry;
/* One 128 by 128 pixel PNG tile of a layer. */
typedef struct spd_tile {
  /* Tile id as stored in the file. */
  int64_t tid;
  /* Column-major: tid = tx*4096 + ty. Keep the quotient at full width. */
  uint64_t tx;
  /* Tile row derived from tid. */
  uint32_t ty;
  /* Owned by the drawing, undecoded. */
  spd_bytes png;
  /* Signature and IHDR only; CRCs, pixels and compression are not validated. */
  bool has_expected_ihdr;
} spd_tile;
/* One drawing layer and its tiles. */
typedef struct spd_layer {
  /* Layer id as stored in the file. */
  uint64_t id;
  /* Layer name. */
  spd_string name;
  /* Value of the layer protobuf field 3; meaning not established. */
  uint64_t field3;
  /* Value of the layer protobuf field 4; meaning not established. */
  uint64_t field4;
  /* True when field3 was present. */
  bool has_field3;
  /* True when field4 was present. */
  bool has_field4;
  /* Number of layer protobuf fields the parser does not know. */
  size_t unknown_field_count;
  /* Complete original protobuf submessage, including unknown/repeated fields.
   */
  spd_bytes raw;
  /* Ascending tid, equivalently (tx, ty): column-major. */
  const spd_tile* tiles;
  /* Number of entries in tiles. */
  size_t tile_count;
} spd_layer;
/* Axis-aligned rectangle in drawing coordinates. */
typedef struct spd_rect {
  /* Top-left corner and size. */
  double x, y, width, height;
  /* True when the rectangle is empty or undefined; other fields are then zero.
   */
  bool is_null;
} spd_rect;
/* Page and viewport metadata of a drawing. */
typedef struct spd_canvas {
  /* Page size and pixels per inch. A presence bit distinguishes missing
   * metadata from a stored zero. */
  double width, height, ppi;
  /* Saved viewport origin and scale. */
  double viewport_x, viewport_y, viewport_scale;
  /* Presence bits for width, height and ppi. */
  bool has_width, has_height, has_ppi;
  /* Presence bits for the viewport values. */
  bool has_viewport_x, has_viewport_y, has_viewport_scale;
  /* Format version, paper mode, template name and info, and writer app version.
   */
  spd_string fmt_ver, paper_mode, template_name, template_info, app_version;
  /* Embedded thumbnail image and template payload. */
  spd_bytes thumbnail, template_data;
} spd_canvas;
/* Parsed drawing. Read-only; release it with spd_drawing_free. */
typedef struct spd_drawing {
  /* Page and viewport metadata. */
  spd_canvas canvas;
  /* Array of layer_count layers. */
  const spd_layer* layers;
  /* Number of entries in layers. */
  size_t layer_count;
  /* Binary key order, independent of SQLite row order or collation. */
  const spd_config_entry* config;
  /* Number of entries in config. */
  size_t config_count;
  /* Number of SQLite tables the parser does not know. */
  size_t extra_table_count;
  /* Total unknown layer protobuf fields over all layers. */
  size_t unknown_layer_field_count;
  /* Number of tiles whose PNG signature or header was not as expected. */
  size_t invalid_tile_count;
  /* True when fmt_ver is not "2". */
  bool unknown_format;
  /* WAL header flags normalized in the private snapshot. No sidecar is read. */
  bool had_wal_header;
  /* Input is copied. All views live until spd_drawing_free. Treat this entire
   * transparent model as read-only. No SQLite connection survives open. */
} spd_drawing;

/* Fixed description of a status code, never null. */
SPD_API const char* spd_status_string(spd_status status);
/* Release a drawing and every view into it. Null is allowed. */
SPD_API void spd_drawing_free(spd_drawing* drawing);
/* Exact byte lookup, including embedded NULs. Null when absent/invalid. */
SPD_API const spd_config_entry* spd_config_find(const spd_drawing* drawing,
                                                const char* key, size_t length);
/* Geometry subtracts the saved viewport: tx*128-vp.x, ty*128-vp.y. Whether
 * that viewport is the page centre or top-left is not established. Its scale
 * is exposed but not applied. Missing origins default to zero. Large integer
 * coordinates may round to double precision. Null arguments yield null rects.
 */
SPD_API spd_rect spd_tile_rect(const spd_drawing* drawing,
                               const spd_tile* tile);
/* Extent of stored tiles, including fully transparent tiles; no pixel decoding.
 * layer may be null to include every layer. Empty extent is a null rectangle.
 */
SPD_API spd_rect spd_painted_bounds(const spd_drawing* drawing,
                                    const spd_layer* layer);
#ifdef __cplusplus
}
#endif
#endif
