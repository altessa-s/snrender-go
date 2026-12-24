/* Copyright 2026 ALTESSA SOLUTIONS INC.
 * Use of this source code is governed by an MIT-style license that can be
 * found in the LICENSE file. */

#include "sn_internal.h"
/* Both output forms accept the same encodings and pixel extents. */
static sn_status bitmap_extent(const sn_bitmap* bitmap, size_t width,
                               size_t height, size_t* count) {
  if (!bitmap || (!bitmap->bytes.data && bitmap->bytes.size))
    return SN_ERR_INVALID_ARGUMENT;
  if (bitmap->encoding == SN_ENCODING_PNG ||
      bitmap->encoding == SN_ENCODING_JPEG)
    return SN_ERR_IMAGE_ENCODING;
  if (bitmap->encoding != SN_ENCODING_RATTA_RLE)
    return SN_ERR_UNSUPPORTED_ENCODING;
  if (!width || !height) return SN_ERR_INVALID_ARGUMENT;
  if (width > SN_MAX_RASTER_PIXELS / height) return SN_ERR_LIMIT;

  *count = width * height;
  return SN_OK;
}

/* Release one independently owned raster; null is accepted. */
void sn_raster_free(sn_raster* result) { free(result); }

/* Release one independently owned code buffer; null is accepted. */
void sn_codes_free(uint8_t* bitmap) { free(bitmap); }

/* Try the older blank-template block size only after an overshoot. */
static bool decode_codes(sn_bytes bytes, size_t pixel_count, uint8_t* pixels) {
  sn_rle_result decoded = sn_rle(bytes, pixel_count, SN_RLE_BLOCK_SIZE, pixels);

  if (decoded == SN_RLE_OVERSHOOT) {
    decoded = sn_rle(bytes, pixel_count, SN_RLE_BLANK_BLOCK_SIZE, pixels);

    if (!decoded)
      sn_log_writef(SN_LOG_DEBUG, "RLE blank-template run length used");
  }

  return decoded == SN_RLE_COMPLETE;
}

/* Decode RATTA_RLE bitmap codes into a newly allocated buffer; see raster.h. */
sn_status sn_bitmap_codes(const sn_bitmap* bitmap, size_t width, size_t height,
                          uint8_t** out, size_t* size, sn_error* err) {
  if (!out || !size) return sn_error_set(err, SN_ERR_INVALID_ARGUMENT, 0);

  size_t pixel_count;
  sn_status status = bitmap_extent(bitmap, width, height, &pixel_count);

  if (status != SN_OK) return sn_error_set(err, status, 0);

  uint8_t* result = malloc(pixel_count);

  if (!result) return sn_error_set(err, SN_ERR_OUT_OF_MEMORY, 0);

  if (!decode_codes(bitmap->bytes, pixel_count, result)) {
    free(result);
    return sn_error_set(err, SN_ERR_MALFORMED, 0);
  }

  *size = pixel_count;
  *out = result;
  return sn_error_set(err, SN_OK, 0);
}

/* Map each decoded code through the chosen palette into independent gray and
 * alpha planes; null palette selects current colors. */
sn_status sn_bitmap_raster(const sn_bitmap* bitmap, size_t width, size_t height,
                           const sn_palette* palette, sn_raster** out,
                           sn_error* err) {
  if (!out) return sn_error_set(err, SN_ERR_INVALID_ARGUMENT, 0);

  size_t count;
  sn_status status = bitmap_extent(bitmap, width, height, &count);

  if (status != SN_OK) return sn_error_set(err, status, 0);

  sn_raster* result = malloc(sizeof *result + count * 2);

  if (!result) return sn_error_set(err, SN_ERR_OUT_OF_MEMORY, 0);

  /* A code is consumed once, so the gray plane can hold it until mapping. */
  uint8_t* gray = (uint8_t*)(result + 1);
  uint8_t* alpha = gray + count;

  *result = (sn_raster){width, height, gray, alpha};
  if (!decode_codes(bitmap->bytes, count, gray)) {
    free(result);
    return sn_error_set(err, SN_ERR_MALFORMED, 0);
  }

  sn_palette current;

  if (!palette) {
    current = sn_palette_current();
    palette = &current;
  }

  for (size_t index = 0; index < count; index++) {
    sn_ink ink = palette->inks[gray[index]];
    gray[index] = ink.gray;
    alpha[index] = ink.alpha;
  }

  *out = result;
  return sn_error_set(err, SN_OK, 0);
}
