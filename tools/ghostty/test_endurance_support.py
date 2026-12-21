"""Check heartbeat framing and process sampling used by sustained browser tests."""

import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from tools.ghostty import endurance
from tools.ghostty.fixtures.browser import websocket_frames


def masked(opcode, payload):
    mask = b'1234'
    length = bytes([len(payload) | 128]) if len(payload) < 126 else b'\xfe' + len(payload).to_bytes(2, 'big')
    return bytes([0x80 | opcode]) + length + mask + bytes(b ^ mask[i % 4] for i, b in enumerate(payload))


class EnduranceSupportTests(unittest.TestCase):
    def test_paused_controls_follow_the_last_decoded_frame(self):
        run = endurance.Endurance(1, 0, None)
        presses = []
        with tempfile.TemporaryDirectory() as temp, patch.object(endurance, 'time') as clock:
            run.frame = Path(temp) / 'frame.raw'
            run.read_frame = run.frame.read_bytes
            decoder = Path(temp) / 'frame.raw.video'
            # Each byte represents a quarter of the picture. P is the pause
            # badge, XX the controls. The last frame arrives during the toggle.
            samples = iter([
                (0.0, b' abc', b'Pabc'),
                (0.1, b' def', b'PdXX'),  # Still moving.
                (0.2, b' def', b'PdXX'),  # Not settled for 150 ms yet.
                (0.3, b' def', b'PaXX'),  # Overlay over the previous picture.
                (0.4, b' def', b'Pdef'),  # New picture without controls.
                (0.5, b' def', b'PdXX'),  # Matching picture and controls.
                (0.6, b' def', b' dXX'),  # Badge faded, controls still drawn.
                (0.7, b' def', b' def'),
            ])

            def wait(predicate, description):
                for now, source, display in samples:
                    clock.monotonic.return_value = now
                    decoder.write_bytes(source)
                    run.frame.write_bytes(display)
                    if result := predicate():
                        return result
                self.fail(description)

            run.until = wait
            clock.monotonic.return_value = 0
            run.key = lambda key: presses.append((key, clock.monotonic()))
            self.assertEqual(run.check_paused_controls(), b'd')
            self.assertEqual(presses, [(b'\x1b[A', 0), (b'\x1b[A', .5)])
            self.assertEqual(clock.monotonic(), .7)

    def test_partial_and_coalesced_heartbeat_frames(self):
        ping = masked(9, b'ping')
        buffer = bytearray(ping[:5])
        self.assertEqual(list(websocket_frames(buffer)), [])
        buffer.extend(ping[5:] + masked(1, b'x' * 130) + masked(8, b''))
        self.assertEqual(list(websocket_frames(buffer)), [(9, b'ping'), (1, b'x' * 130), (8, b'')])
        self.assertEqual(buffer, b'')

    def test_oversized_or_unmasked_frames_are_rejected(self):
        for payload in (b'\x89\x01x', b'\x81\xff' + (2 << 20).to_bytes(8, 'big')):
            with self.subTest(payload=payload), self.assertRaises(ValueError):
                list(websocket_frames(bytearray(payload)))

    def test_resource_sample_records_identity_and_absent_process(self):
        sample = endurance.resources(os.getpid())
        self.assertEqual(sample['pid'], os.getpid())
        self.assertGreater(sample['rss_kib'], 0)
        self.assertGreater(sample['fds'], 0)
        self.assertTrue(sample['start'].isdigit())
        self.assertIsNone(endurance.resources(-1))

    def test_rotation_during_snapshot(self):
        with tempfile.TemporaryDirectory() as temp:
            run = endurance.Endurance(1, 1, Path(temp) / "report")
            current = run.diagnostics = Path(temp) / "current"
            prior = Path(str(current) + ".1")
            prior.write_bytes(b'{"msg":"playback.end","playback":1}\n')
            current.write_bytes(b'{"msg":"playback.end","playback":2}\n')
            original = Path.read_bytes
            rotated = False

            def read_then_rotate(path):
                nonlocal rotated
                data = original(path)
                if path == prior and not rotated:
                    current.replace(prior)
                    current.write_bytes(b'{"msg":"browser.home"}\n')
                    rotated = True
                return data

            with patch.object(Path, "read_bytes", read_then_rotate):
                snapshot = run.events()
            previous = max((e.get("playback", 0) for e in snapshot), default=0)
            self.assertEqual(previous, 2, "rotation hid the most recent playback ID")

    def test_new_playback_ignores_stale_start_after_missing_snapshot(self):
        run = endurance.Endurance(1, 1, None)
        run.process = Mock()
        run.process.poll.return_value = None
        run.remember_children = lambda: None
        first = {'msg': 'playback.start', 'playback': 1}
        second = {'msg': 'playback.start', 'playback': 2}
        with patch.object(run, 'events', side_effect=[[first], [], [first, second]]):
            self.assertEqual(run.next_playback('first'), 1)
            self.assertEqual(run.next_playback('second'), 2)
