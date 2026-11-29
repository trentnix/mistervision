//go:build linux && arm && cgo

package displaymode

/*
#define _FILE_OFFSET_BITS 64
#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <sys/mman.h>
#include <time.h>
#include <unistd.h>

// FPGA manager GPO/GPI registers, as used by Main_MiSTer fpga_io.cpp.
#define YC_MAP_BASE 0xFF706000u
#define YC_MAP_SIZE 4096u
#define YC_GPO 0x10u
#define YC_GPI 0x14u
#define YC_STROBE (1u << 17)
#define YC_IO_EN (1u << 20)

static volatile uint32_t *yc_gpo, *yc_gpi;
static void *yc_map;

static int yc_open(void) {
    int fd = open("/dev/mem", O_RDWR | O_SYNC | O_CLOEXEC);
    if (fd < 0) return errno;
    yc_map = mmap(NULL, YC_MAP_SIZE, PROT_READ | PROT_WRITE, MAP_SHARED, fd, YC_MAP_BASE);
    int map_error = errno;
    close(fd);
    if (yc_map == MAP_FAILED) { yc_map = NULL; return map_error; }
    yc_gpo = (volatile uint32_t *)((uint8_t *)yc_map + YC_GPO);
    yc_gpi = (volatile uint32_t *)((uint8_t *)yc_map + YC_GPI);
    if ((int32_t)*yc_gpi < 0) return ENODEV; // GPI[31]: FPGA not ready
    return 0;
}

static void yc_close(void) {
    if (yc_map) munmap(yc_map, YC_MAP_SIZE);
    yc_map = NULL;
}

static int yc_wait(int high) {
    struct timespec start, now;
    clock_gettime(CLOCK_MONOTONIC, &start);
    for (unsigned n = 0; ; ++n) {
        if (!!(*yc_gpi & YC_STROBE) == high) return 0;
        if (!(n & 1023)) {
            clock_gettime(CLOCK_MONOTONIC, &now);
            if ((now.tv_sec - start.tv_sec) * 1000000000LL + now.tv_nsec - start.tv_nsec > 60000000) return ETIMEDOUT;
        }
    }
}

// One 16-bit transfer, like Main's fpga_spi(): returns the FPGA's reply word.
static int yc_word(uint16_t word, uint16_t *reply) {
    uint32_t value = (*yc_gpo & ~(0xFFFFu | YC_STROBE)) | word;
    *yc_gpo = value;
    *yc_gpo = value | YC_STROBE;
    int error = yc_wait(1);
    *yc_gpo = value;
    if (!error) error = yc_wait(0);
    if (reply) *reply = (uint16_t)*yc_gpi;
    return error;
}

static void yc_io(int enable) {
    uint32_t value = *yc_gpo | 0x80000000u;
    *yc_gpo = enable ? (value | YC_IO_EN) : (value & ~YC_IO_EN);
}

static int yc_read_vres(uint16_t out[20]) {
    int error = yc_open();
    if (error) { yc_close(); return error; }
    yc_io(1);
    error = yc_word(0x23, NULL);
    for (int i = 0; !error && i < 20; i++) error = yc_word(0, &out[i]);
    yc_io(0);
    yc_close();
    return error;
}

static int yc_send(const uint16_t *words, int count) {
    int error = yc_open();
    if (error) { yc_close(); return error; }
    yc_io(1);
    error = yc_word(0x41, NULL);
    for (int i = 0; !error && i < count; i++) error = yc_word(words[i], NULL);
    yc_io(0);
    yc_close();
    return error;
}
*/
import "C"

import (
	"fmt"
	"syscall"
	"unsafe"
)

// readVideoInfo reads UIO_GET_VRES. Main must be paused.
func readVideoInfo() (videoInfo, error) {
	var words [20]C.uint16_t
	if code := C.yc_read_vres(&words[0]); code != 0 {
		return videoInfo{}, fmt.Errorf("read core video: %w", syscall.Errno(code))
	}
	var w [20]uint16
	for i := range w {
		w[i] = uint16(words[i])
	}
	return parseVideoInfo(w), nil
}

// sendYC writes UIO_SET_YC_PAR. Main must be paused.
func sendYC(p ycParams) error {
	words := p.words()
	if code := C.yc_send((*C.uint16_t)(unsafe.Pointer(&words[0])), C.int(len(words))); code != 0 {
		return fmt.Errorf("send Y/C parameters: %w", syscall.Errno(code))
	}
	return nil
}
