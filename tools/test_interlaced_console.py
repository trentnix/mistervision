"""Exercise console handoff with a graphics-mode Scripts console and delayed input."""
import pathlib
import subprocess
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[1]


class InterlacedConsoleTest(unittest.TestCase):
    def test_handoff_acknowledgment_and_crash_restoration(self):
        source = (ROOT / "internal/mister/displaymode/console_linux.go").read_text()
        native = source.split("/*", 1)[1].split("*/", 1)[0]
        includes, implementation = native.split("static int console_fds", 1)
        harness = includes + r'''
#include <assert.h>
#include <stdarg.h>
static int active = 2, modes[3] = {KD_TEXT, KD_GRAPHICS, KD_GRAPHICS};
static int keyboard = K_UNICODE, keyboard_failure;
static int switch_locked, terminal_stale, terminal_reopens;
static int key_writes, destroyed, acknowledged, never_ready, short_write, create_failure;
static int mock_open(const char *path, int flags, ...) {
    if (!strcmp(path, "/dev/tty0")) return 12;
    if (!strcmp(path, "/dev/tty1")) return 10;
    if (!strcmp(path, "/dev/tty2")) { terminal_stale = 0; terminal_reopens++; return 11; }
    assert(!strcmp(path, "/dev/uinput"));
    return 9;
}
static int mock_close(int fd) { return 0; }
static int mock_usleep(useconds_t duration) { return 0; }
static int mock_ioctl(int fd, unsigned long request, ...) {
    if (fd == 11 && terminal_stale) { errno = EIO; return -1; }
    va_list args;
    va_start(args, request);
    if (request == KDGETMODE) *va_arg(args, int *) = modes[fd == 12 ? active - 1 : fd - 10];
    else if (request == KDSETMODE) modes[fd == 12 ? active - 1 : fd - 10] = va_arg(args, int);
    else if (request == KDGKBMODE || request == KDSKBMODE) {
        assert(fd == 10); // Only VT1 runs the login prompt.
        if (request == KDGKBMODE) *va_arg(args, int *) = keyboard;
        else if (keyboard_failure) { va_end(args); errno = EIO; return -1; }
        else keyboard = va_arg(args, int);
    } else if (request == VT_GETSTATE) va_arg(args, struct vt_stat *)->v_active = active;
    else if (request == VT_ACTIVATE) {
        int target = va_arg(args, int);
        // A graphics console blocks the switch that Main waits to complete.
        if (!switch_locked && modes[active - 1] == KD_TEXT) active = target;
    } else if (request == VT_UNLOCKSWITCH) switch_locked = 0;
    else if (request == UI_DEV_CREATE && create_failure) {
        va_end(args);
        errno = EIO;
        return -1;
    } else if (request == UI_SET_KEYBIT) {
        assert(va_arg(args, int) != KEY_F12);
    } else if (request == UI_DEV_DESTROY) destroyed++;
    va_end(args);
    return 0;
}
static ssize_t mock_write(int fd, const void *data, size_t size) {
    if (fd == 11 && terminal_stale) { errno = EIO; return -1; }
    if (fd != 9 || size == sizeof(struct uinput_user_dev)) return size;
    if (short_write) { errno = 0; return size - 1; }
    const struct input_event *event = data;
    key_writes++;
    assert(event->code == KEY_F9);
    // Drop the first F9 press, as if Main discovered input late.
    if (key_writes > 2 && !never_ready && event->code == KEY_F9 && event->value) {
        assert(modes[active - 1] == KD_TEXT);
        active = 1;
        acknowledged++;
    }
    return size;
}
#define open mock_open
#define close mock_close
#define ioctl mock_ioctl
#define write mock_write
#define usleep mock_usleep
''' + "static int console_fds" + implementation + r'''
int main(void) {
    assert(console_prepare() == 0);
    // Preparation must not toggle the menu or change the active console.
    assert(active == 2 && key_writes == 0 && keyboard_created);
    assert(keyboard == K_UNICODE);
    assert(console_enable() == 0);
    assert(active == 1 && acknowledged == 1 && key_writes == 4);
    assert(destroyed == 1 && modes[0] == KD_TEXT && modes[1] == KD_TEXT);
    // Remote and keyboard presses must not reach the login prompt on VT1.
    assert(keyboard == K_OFF);
    // Simulate a child crash while the visible console is still in graphics.
    modes[0] = KD_GRAPHICS;
    terminal_stale = 1; // ConsoleMode removed the original tty2.
    assert(console_restore() == 0);
    assert(active == 2 && modes[0] == KD_TEXT && modes[1] == KD_GRAPHICS);
    assert(!terminal_stale && terminal_reopens >= 2);
    assert(keyboard == K_UNICODE);
    // A repeated restore must not replay the saved mode.
    keyboard = K_XLATE;
    assert(console_restore() == 0);
    assert(keyboard == K_XLATE);
    assert(destroyed == 1 && keyboard_fd == -1);

    // An unsupported keyboard mode change must not prevent startup.
    keyboard_failure = 1;
    key_writes = 0;
    assert(console_prepare() == 0);
    assert(console_enable() == 0);
    assert(console_restore() == 0);
    assert(active == 2 && keyboard == K_XLATE);
    keyboard_failure = 0;
    destroyed = 1;

    never_ready = 1;
    key_writes = 0;
    assert(console_prepare() == 0);
    assert(console_enable() == ETIMEDOUT);
    assert(key_writes == 12 && destroyed == 1 && keyboard == K_XLATE);
    assert(console_restore() == 0);
    assert(active == 2 && modes[0] == KD_TEXT && modes[1] == KD_GRAPHICS);

    short_write = 1;
    assert(console_prepare() == 0);
    assert(console_enable() == EIO);
    assert(console_restore() == 0);
    assert(active == 2 && modes[0] == KD_TEXT && modes[1] == KD_GRAPHICS);
    assert(destroyed == 3);

    // Failed device registration still restores both saved console modes.
    create_failure = 1;
    assert(console_prepare() == EIO);
    assert(console_restore() == 0);
    assert(destroyed == 3 && keyboard_fd == -1);
    assert(active == 2 && modes[0] == KD_TEXT && modes[1] == KD_GRAPHICS);
    // ConsoleMode can leave VT3 in graphics mode and lock VT switching.
    active = 3;
    modes[2] = KD_GRAPHICS;
    switch_locked = 1;
    assert(console_unlock() == 0);
    assert(active == 1 && !switch_locked && modes[2] == KD_TEXT);
    return 0;
}
'''
        with tempfile.TemporaryDirectory() as directory:
            program = pathlib.Path(directory) / "console.c"
            binary = pathlib.Path(directory) / "console"
            program.write_text(harness)
            subprocess.run(["cc", "-D_GNU_SOURCE", "-fsanitize=undefined", str(program), "-o", str(binary)], check=True)
            subprocess.run([str(binary)], check=True)
