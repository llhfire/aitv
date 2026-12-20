import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import retention


class RetentionTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.releases = self.root / "releases"
        self.releases.mkdir()
        self.mounts = self.root / "mountinfo"
        self.mounts.write_text("42 1 8:1 / / rw - ext4 /dev/vda1 rw\n")
        mounts = patch.object(retention, "MOUNTS", self.mounts)
        mounts.start()
        self.addCleanup(mounts.stop)
        self.paths = []
        for i in range(8):
            p = self.releases / f"20261220-test-{i}"
            self.paths.append(p)
            p.mkdir()
            (p / "plugin-packages").mkdir()
            for name in ("dist/index.html", "agent-host/server.mjs", "creative-preview"):
                (p / name).parent.mkdir(exist_ok=True)
                (p / name).write_text("version")
            (p / "creative-preview").chmod(0o755)
            os.utime(p / "creative-preview", (i + 1, i + 1))

    def test_dry_run_then_clean_twice_with_shared_assets(self):
        current = self.paths[-1]
        shared = self.paths[0] / "dist/shared.js"
        os.link(current / "dist/index.html", shared)
        with patch.object(retention, "active_release", return_value=current), \
             patch.object(retention, "protected_paths", return_value={current, self.paths[-2]}), \
             patch.object(retention, "clean_cache"):
            retention.run(self.root, False)
            self.assertEqual(set(self.releases.iterdir()), set(self.paths))
            for _ in range(2):
                retention.run(self.root, True)
                self.assertEqual(set(self.releases.iterdir()), set(self.paths[-5:]))
                self.assertEqual((current / "dist/index.html").read_text(), "version")

    def test_older_active_and_rollback_are_pinned(self):
        kept, old = retention.plan(self.releases, {self.paths[0], self.paths[2]})
        self.assertEqual(old, [self.paths[1]])
        self.assertEqual(len(kept), 7)

    def test_unknown_layout_and_symlinks_are_not_pruned(self):
        (self.paths[0] / "backup").mkdir()
        (self.paths[1] / "dist/index.html").unlink()
        (self.releases / "20261220-extra").symlink_to(self.paths[-1])
        kept, old = retention.plan(self.releases, {self.paths[-1]})
        self.assertEqual(len(kept), 5)
        self.assertEqual(old, [self.paths[2]])
        with self.assertRaises(RuntimeError):
            retention.plan(self.releases, {self.paths[1]})

    def test_nested_mount_stops_before_first_removal(self):
        self.mounts.write_text(f"42 1 8:1 / {self.paths[2]}/dist rw - ext4 /dev/vda1 rw\n")
        with patch.object(retention, "active_release", return_value=self.paths[-1]), \
             patch.object(retention, "protected_paths", return_value={self.paths[-1]}):
            with self.assertRaisesRegex(RuntimeError, "mount inside"):
                retention.run(self.root, True)
        self.assertEqual(set(self.releases.iterdir()), set(self.paths))

    def test_busy_build_leaves_everything_alone(self):
        with patch.object(retention, "active_release", return_value=self.paths[-1]), \
             patch.object(retention, "protected_paths", return_value=None), \
             patch.object(retention, "clean_cache") as clean:
            retention.run(self.root, True)
            clean.assert_not_called()
        self.assertEqual(set(self.releases.iterdir()), set(self.paths))

    def test_only_project_compiler_cache_is_targeted(self):
        cache = self.root / "build/gocache"
        cache.mkdir(parents=True)
        (cache / "README").write_text("go build cache")
        with patch.object(retention, "output", side_effect=["1", str(3 << 30), str(3 << 30)]), \
             patch.object(retention.subprocess, "run") as runner:
            retention.clean_cache(self.root, True)
            retention.clean_cache(self.root, False)
            runner.assert_not_called()
            retention.clean_cache(self.root, True)
            runner.assert_called_once()
            self.assertEqual(runner.call_args.args[0][1:], ["clean", "-cache"])
            self.assertEqual(runner.call_args.kwargs["env"]["GOCACHE"], str(cache))


if __name__ == "__main__":
    unittest.main()
