import json
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from levelrail import Client  # noqa: E402


class Recorder(Client):
    def __init__(self):
        super().__init__("http://127.0.0.1:1", "tok")
        self.calls = []

    def invoke(self, op_id, params=(), query=None, body=None, idempotency_key=None):
        self.calls.append((op_id, list(params), json.dumps(body, sort_keys=True)))
        return {}, {}


class AdminHelpersTest(unittest.TestCase):
    def test_requests(self):
        c = Recorder()
        c.get_pending_changes("web")
        c.list_pending_changes()
        c.apply_pending_changes("web")
        c.copy_alert_rules("web", ["api"], dry_run=True)
        c.plan_backup_target_move("a", "b")
        c.move_backup_target("a", "b", "h")
        c.get_node_patch_batch()
        c.start_node_patch_batch([{"node_id": "n1", "preview_id": "p1"}])
        c.stop_node_patch_batch()
        c.get_node_os_updates("n1")
        c.set_node_os_updates("n1", False)
        self.assertEqual(
            c.calls,
            [
                ("handlePendingChanges", ["web"], "null"),
                ("handleFleetPendingChanges", [], "null"),
                ("handleApplyPending", ["web"], "{}"),
                ("handleCopyAlertRules", ["web"], '{"dry_run": true, "targets": ["api"]}'),
                ("handleMoveBackupTarget", ["a"], '{"dry_run": true, "to": "b"}'),
                ("handleMoveBackupTarget", ["a"], '{"plan_hash": "h", "to": "b"}'),
                ("handleGetNodePatchBatch", [], "null"),
                (
                    "handleStartNodePatchBatch",
                    [],
                    '{"confirm": true, "servers": [{"node_id": "n1", "preview_id": "p1"}]}',
                ),
                ("handleStopNodePatchBatch", [], "{}"),
                ("handleGetNodeOSUpdates", ["n1"], "null"),
                ("handleSetNodeOSUpdates", ["n1"], '{"enabled": false}'),
            ],
        )


if __name__ == "__main__":
    unittest.main()
