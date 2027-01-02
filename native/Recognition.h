#pragma once
#include <stdint.h>
#include <stddef.h>
#include <string.h>

#ifdef _WIN32
#define SAY_AUDIO extern "C" __declspec(dllexport)
#else
#define SAY_AUDIO static inline
#endif

static inline int say_sample(const uint8_t *p) {
    return (int16_t)(p[0] | (p[1] << 8));
}

// Choose a quiet 20 ms window near the boundary without losing the tail.
SAY_AUDIO int say_cut(const uint8_t *p, int bytes, int limit) {
    if (bytes <= limit) return bytes;
    const int reserve = limit / 4 < 32000 ? limit / 4 : 32000;
    const int search = limit / 2 < 128000 ? limit / 2 : 128000;
    int cut = limit;
    int64_t best = INT64_MAX;
    int last = (bytes - reserve) / 640 * 640;
    for (int end = last < limit ? last : limit; end >= 640 && end > limit - search; end -= 640) {
        int64_t energy = 0;
        for (int i = end - 640; i < end; i += 2) {
            int64_t s = say_sample(p + i);
            energy += s * s;
        }
        if (energy < best) { best = energy; cut = end; }
    }
    return cut;
}

SAY_AUDIO int say_voiced(const uint8_t *p, int bytes) {
    int count = 0;
    for (int i = 0; i + 1 < bytes; i += 2) {
        int s = say_sample(p + i);
        if ((s > 320 || s < -320) && ++count > 100) return 1;
    }
    return 0;
}

static inline uint16_t say_crc(const uint8_t *p, int n, int bits, unsigned polynomial) {
    unsigned v = 0;
    for (int i = 0; i < n; ++i) {
        v ^= (unsigned)p[i] << (bits - 8);
        for (int j = 0; j < 8; ++j)
            v = (v << 1) ^ ((v & (1u << (bits - 1))) ? polynomial : 0);
    }
    return (uint16_t)v;
}

// FLAC STREAMINFO and fixed-block verbatim frames, mono 16 kHz PCM16.
// A 50-second part has at most 196 frames, so frame indices fit in two bytes.
SAY_AUDIO int say_flac(const uint8_t *p, int bytes, uint8_t *out, int capacity) {
    if (!p || !out || bytes <= 0 || bytes > 1600000 || (bytes & 1) ||
        capacity < bytes + 42 + 12 * ((bytes + 8191) / 8192)) return 0;
    memset(out, 0, 42);
    memcpy(out, "fLaC", 4);
    out[4] = 0x80; out[7] = 34;
    out[8] = out[10] = 0x10;
    uint64_t info = ((uint64_t)16000 << 44) | ((uint64_t)15 << 36) | (bytes / 2);
    for (int i = 0; i < 8; i++) out[25-i] = (uint8_t)(info >> (8*i));
    int pos = 42;
    for (int frame = 0; bytes > 0; ++frame) {
        int start = pos;
        int n = bytes < 8192 ? bytes : 8192;
        out[pos++] = 0xff; out[pos++] = 0xf8;
        out[pos++] = 0x70; out[pos++] = 0x08;
        if (frame < 128) out[pos++] = (uint8_t)frame;
        else {
            out[pos++] = (uint8_t)(0xc0 | (frame >> 6));
            out[pos++] = (uint8_t)(0x80 | (frame & 63));
        }
        out[pos++] = (uint8_t)((n / 2 - 1) >> 8);
        out[pos++] = (uint8_t)(n / 2 - 1);
        out[pos] = (uint8_t)say_crc(out + start, pos - start, 8, 7);
        ++pos;
        out[pos++] = 2;
        for (int i = 0; i < n; i += 2) {
            out[pos++] = p[i+1];
            out[pos++] = p[i];
        }
        uint16_t crc = say_crc(out + start, pos - start, 16, 0x8005);
        out[pos++] = (uint8_t)(crc >> 8);
        out[pos++] = (uint8_t)crc;
        p += n; bytes -= n;
    }
    return pos;
}
#undef SAY_AUDIO
