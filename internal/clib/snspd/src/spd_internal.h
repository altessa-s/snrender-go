/* Copyright 2026 ALTESSA SOLUTIONS INC.
 * Use of this source code is governed by an MIT-style license that can be
 * found in the LICENSE file. */
#ifndef SPD_INTERNAL_H
#define SPD_INTERNAL_H
#include <stdalign.h>
#include <stdlib.h>

#include "snspd/snspd.h"

/* Memory and work accounting for one parse. */
typedef struct spd_meter {
  /* Bytes currently allocated through the meter, headers included. */
  size_t live;
  /* Largest allowed value of live. */
  size_t ceiling;
  /* Work units still available. */
  uint64_t work;
  /* First budget or allocation failure recorded, SPD_OK otherwise. */
  spd_status status;
} spd_meter;
/* Allocation header, forward declaration. */
typedef union spd_block spd_block;
/* Header placed before every metered allocation, padded to maximum alignment.
 */
union spd_block {
  /* Forces the header to maximum alignment. */
  max_align_t alignment;
  /* Header contents. */
  struct {
    /* Payload size in bytes, without the header. */
    size_t size;
    /* Next block kept by the owner, used only for retained blocks. */
    spd_block* next;
  } h;
};
/* Allocation that holds the drawing and the chain of blocks it keeps. */
typedef struct spd_owner {
  /* Public model, must stay the first member. */
  spd_drawing drawing;
  /* Head of the list of blocks freed with the drawing. */
  spd_block* blocks;
} spd_owner;
/* Format a diagnostic and send it to the installed log sink, if any. */
void spd__internal_log_writef(spd_log_level level, const char* format, ...);
/* Spend work units; record SPD_ERR_LIMIT and return false when too few remain.
 */
bool spd__internal_charge(spd_meter* meter, uint64_t work);
/* Allocate size bytes under the memory ceiling; null with meter status set on
 * failure. */
void* spd__internal_alloc(spd_meter* meter, size_t size);
/* Free a block from spd__internal_alloc and release its bytes from the meter.
 * Null is allowed. */
void spd__internal_dealloc(spd_meter* meter, void* data);
/* Allocate a block that the owner frees in spd_drawing_free. */
void* spd__internal_keep(spd_owner* owner, spd_meter* meter, size_t size);
#endif
