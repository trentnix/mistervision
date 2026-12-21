"""Exercise the built browser and real decoder repeatedly against a local fixture.

No user configuration, media-server account, terminal graphics, or audio device
is used. JSON reports retain timings and Linux resource samples for comparison.
"""

import argparse
import ctypes.util
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import threading
import time
import unittest

from .fixtures.browser import BINARY, BrowserFixture, Scenario


def resources(pid):
    """Read Linux process identity and counters without collecting private arguments."""
    path = Path('/proc') / str(pid)
    try:
        stat = (path / 'stat').read_text().rsplit(')', 1)[1].split()
        status = dict(line.split(':', 1) for line in (path / 'status').read_text().splitlines())
        children = set()
        for task in (path / 'task').iterdir():
            try:
                children.update(map(int, (task / 'children').read_text().split()))
            except FileNotFoundError:
                pass
        try:
            fds = len(list((path / 'fd').iterdir()))
        except PermissionError:
            fds = None  # Linux can revoke access while a child exits.
        return {'pid': pid, 'start': stat[19], 'rss_kib': int(status.get('VmRSS', '0').split()[0]),
                'fds': fds, 'threads': int(status['Threads']),
                'children': sorted(children)}
    except (FileNotFoundError, ProcessLookupError):
        return None


class Endurance(BrowserFixture):
    """Run repeated controls, stream-open failures, cancellation, and recovery."""

    def __init__(self, cycles, seconds, report):
        super().__init__('exercise')
        self.cycles, self.seconds, self.report = cycles, seconds, report
        self.samples = []
        self.seen_children = {}
        self.last_playback = 0
        self.last_ready = 0

    def events(self):
        """Read complete diagnostic records, including the previous rotated file."""
        previous = Path(str(self.diagnostics) + '.1')
        # Rotation renames the active file between reads. Retry if we saw
        # different generations, and ignore a partially written last line.
        for _ in range(3):
            try:
                before = self.diagnostics.stat()
                try:
                    old = previous.read_bytes()
                except FileNotFoundError:
                    old = b''
                current = self.diagnostics.read_bytes()
                if os.path.samestat(before, self.diagnostics.stat()):
                    return [json.loads(line) for data in (old, current)
                            for line in data.split(b'\n')[:-1]]
            except FileNotFoundError:
                continue
        return []

    def until(self, predicate, description, timeout=12):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            self.assertIsNone(self.process.poll(), 'browser exited: ' + description)
            result = predicate()
            if result:
                return result
            self.remember_children()
            time.sleep(.025)
        self.fail('timed out: ' + description + '; recent events: ' + json.dumps(self.events()[-8:]))

    def remember_children(self):
        """Track decoder identities so PID reuse cannot hide or misidentify a leak."""
        sample = resources(self.process.pid)
        if sample:
            for pid in sample['children']:
                child = resources(pid)
                if child:
                    self.seen_children[pid] = child['start']

    def event(self, name, playback=None, **values):
        return next((e for e in reversed(self.events()) if e['msg'] == name
                     and (playback is None or e.get('playback') == playback)
                     and all(e.get(k) == v for k, v in values.items())), None)

    def video_regions(self, frame=None):
        """Sample unobstructed video and the lower half where the controls appear."""
        # Ignore the fading transport badge in the top quarter.
        if frame is None:
            frame = self.read_frame()
        return frame[len(frame) // 4:len(frame) // 2], frame[len(frame) // 2:]

    def check_paused_controls(self):
        """Compare the displayed controls with the decoder's clean paused frame."""
        decoder = Path(str(self.frame) + '.video')
        previous, since = None, 0

        def matches(visible):
            # Pause can precede the last frame publication. Follow the decoder
            # until it settles, even if that frame arrives after a key press.
            nonlocal previous, since
            source = decoder.read_bytes()
            now = time.monotonic()
            if source != previous:
                previous, since = source, now
            if now - since < .15:
                return None

            picture, clean = self.video_regions(source)
            current, lower = self.video_regions()
            if current == picture and (lower != clean) == visible:
                return picture

        self.key(b'\x1b[A')
        self.until(lambda: matches(True), 'controls visible while paused')
        self.key(b'\x1b[A')
        return self.until(lambda: matches(False), 'clean paused frame restored')

    def command(self, command, **values):
        self.remote_commands.put({'MessageType': 'Playstate', 'Data': {'Command': command, **values}})

    def next_playback(self, description):
        """Consume one fresh start, even if rotation hid the previous session."""
        event = self.until(lambda: next((e for e in self.events() if e['msg'] == 'playback.start'
                                        and e['playback'] > self.last_playback), None), description)
        self.last_playback = event['playback']
        return self.last_playback

    def wait_ready(self, playback):
        self.until(lambda: self.event('playback.first-position', playback), 'decoded first frame')
        event = self.until(lambda: next((e for e in self.events() if e['msg'] == 'browser.playback-ready'
                                        and e['generation'] > self.last_ready), None), 'browser accepted playback')
        self.last_ready = event['generation']

    def play(self, item, failure=False):
        started = time.monotonic()
        self.remote_commands.put({'MessageType': 'Play', 'Data': {
            'PlayCommand': 'PlayNow', 'ItemIds': [item], 'StartPositionTicks': 0}})
        playback = self.next_playback('new playback')
        if failure:
            self.until(lambda: self.event('playback.end', playback, failed=True), 'failed stream reported')
        else:
            self.wait_ready(playback)
        return playback, (time.monotonic() - started) * 1000

    def stop_playback(self, playback):
        self.command('Stop')
        self.until(lambda: self.event('playback.end', playback), 'playback stopped')
        self.until(lambda: not resources(self.process.pid)['children'], 'decoder reaped')

    def exercise(self):
        started = time.monotonic()
        outcome = {'passed': False, 'samples': self.samples}
        self.addCleanup(self.write_report, outcome, started)
        self.addCleanup(self.reap_leaked_children)
        media = subprocess.check_output([
            'ffmpeg', '-v', 'error', '-f', 'lavfi', '-i', 'testsrc2=s=320x180:r=24',
            '-f', 'lavfi', '-i', 'sine=frequency=440:sample_rate=48000', '-t', '30',
            '-c:v', 'mpeg2video', '-c:a', 'mp2', '-f', 'mpegts', 'pipe:1'], timeout=30)
        browser_started = time.monotonic()
        self.start_browser(Scenario(player='decode', media=media, remote_control=True))
        self.addCleanup(self.save_evidence)
        startup_ms = (time.monotonic() - browser_started) * 1000
        self.until(lambda: any(p == '/Sessions/Capabilities/Full' for p, _ in self.reports), 'remote registration')
        navigation_started = time.monotonic()
        self.key(b'b')
        self.wait_request('/Items', ParentId='view-movies', StartIndex=0)
        navigation_ms = (time.monotonic() - navigation_started) * 1000
        cycle = 0
        while cycle < self.cycles or time.monotonic() - started < self.seconds:
            item = f'movie-tricky-{cycle % 2}'
            playback, ready_ms = self.play(item)
            # Observe a real moving image, then exercise local controls.
            picture, _ = self.video_regions()
            self.until(lambda: self.video_regions()[0] != picture, 'decoded frame advancement')
            self.command('Pause')
            self.until(lambda: self.event('playback.pause', playback, paused=True), 'pause')
            paused = self.check_paused_controls()
            self.command('Unpause')
            self.until(lambda: self.event('playback.pause', playback, paused=False), 'resume')
            self.until(lambda: self.video_regions()[0] != paused, 'motion after hiding controls')
            seek_started = time.monotonic()
            self.key(b'll')
            playback = self.next_playback('seek replacement')
            self.wait_ready(playback)
            seek_ms = (time.monotonic() - seek_started) * 1000
            self.stop_playback(playback)
            # The next attempt fails at stream open. Restore service and retry.
            self.media_unavailable.set()
            self.play(item, failure=True)
            self.media_unavailable.clear()
            playback, recovery_ms = self.play(item)
            self.stop_playback(playback)
            # Hold response headers, then cancel before a decoder can start.
            gate = threading.Event()
            self.video_response_gate = gate
            before = len(self.requests)
            self.remote_commands.put({'MessageType': 'Play', 'Data': {
                'PlayCommand': 'PlayNow', 'ItemIds': [item]}})
            try:
                pending = self.next_playback('blocked playback')
                self.until(lambda: any('/Videos/' in p for p in self.requests[before:]), 'blocked stream request')
                self.command('Stop')
                self.until(lambda: self.event('playback.end', pending, canceled=True), 'canceled stream cleanup')
            finally:
                gate.set()
                self.video_response_gate = None
            self.until(lambda: not resources(self.process.pid)['children'], 'no orphan decoder')
            # A recovered run must still decode after cancellation.
            playback, _ = self.play(item)
            self.stop_playback(playback)
            sample = resources(self.process.pid)
            sample.update(cycle=cycle + 1, playback_ready_ms=ready_ms, seek_ms=seek_ms, recovery_ms=recovery_ms)
            self.samples.append(sample)
            print(f'Cycle {cycle + 1}: decoded, sought, recovered; RSS {sample["rss_kib"]} KiB', flush=True)
            cycle += 1
        self.stop()
        self.assertEqual(self.process.returncode, 0)
        for pid, identity in self.seen_children.items():
            child = resources(pid)
            self.assertTrue(child is None or child['start'] != identity, 'orphan decoder after exit')
        outcome.update(passed=True, startup_ms=startup_ms, navigation_ms=navigation_ms)

    def reap_leaked_children(self):
        """Clean up tracked decoders even if the main test assertion fails."""
        leaked = []
        for pid, identity in self.seen_children.items():
            child = resources(pid)
            if child is not None and child['start'] == identity:
                leaked.append(pid)
                try:
                    os.kill(pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
        self.assertFalse(leaked, f'decoders survived browser shutdown: {leaked}')

    def save_evidence(self):
        """Keep fixture diagnostics before temporary data is removed."""
        self.report.parent.mkdir(parents=True, exist_ok=True)
        self.report.with_suffix('.events.json').write_text(json.dumps(self.events(), indent=2) + '\n')

    def write_report(self, outcome, started):
        outcome['elapsed_seconds'] = time.monotonic() - started
        outcome['binary'] = str(BINARY)
        with BINARY.open('rb') as binary:
            outcome['binary_sha256'] = hashlib.file_digest(binary, 'sha256').hexdigest()
        outcome['resources'] = {name: {'first': self.samples[0][name], 'last': self.samples[-1][name],
                                      'min': min(s[name] for s in self.samples),
                                      'max': max(s[name] for s in self.samples)}
                                for name in ('rss_kib', 'fds', 'threads')
                                if self.samples and all(s[name] is not None for s in self.samples)}
        self.report.parent.mkdir(parents=True, exist_ok=True)
        self.report.write_text(json.dumps(outcome, indent=2) + '\n')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--cycles', type=int, default=2)
    parser.add_argument('--seconds', type=int, default=0, help='minimum run time; finish the current cycle')
    parser.add_argument('--report', type=Path, default=Path('build/reports/endurance.json'))
    args = parser.parse_args()
    if args.cycles < 1 or args.seconds < 0:
        parser.error('cycles must be positive and seconds must be nonnegative')
    if not BINARY.is_file() or not shutil.which('ffmpeg') or not ctypes.util.find_library('mpv') or not Path('/proc/self/status').is_file():
        parser.error('build the host client and install FFmpeg and libmpv on Linux')
    result = unittest.TextTestRunner(verbosity=2).run(Endurance(args.cycles, args.seconds, args.report))
    raise SystemExit(not result.wasSuccessful())


if __name__ == '__main__':
    main()
