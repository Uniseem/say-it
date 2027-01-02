#include <stddef.h>
#include <stdint.h>
void *tinyasr_load(const uint8_t *, size_t, const uint8_t *, size_t, char *, size_t);
void tinyasr_free(void *);
void *tinyasr_session_new(const void *, const char *, double (*)(void), uint32_t, int32_t, char *, size_t);
const char *tinyasr_session_push(void *, const float *, size_t);
const char *tinyasr_session_finish(void *);
void tinyasr_session_free(void *);
#include "../Recognition.h"
