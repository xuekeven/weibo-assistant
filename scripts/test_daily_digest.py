import importlib.util
import json
from datetime import date
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location("daily_digest", Path(__file__).with_name("daily-digest.py"))
digest_module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(digest_module)


class RelayResponse:
    def __enter__(self):
        return self

    def __exit__(self, *_):
        return False

    def read(self, *_):
        return b'{"errcode":0,"errmsg":"ok"}'


class DailyDigestTextTest(unittest.TestCase):
    def test_december_report_saves_template_data_to_database_without_png(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            messages = [{"id": 1, "at": "2026-11-30T10:00:00+08:00", "sender": "群友",
                         "type": "text", "content": "讨论股市"}]
            digest = {"headline": "话题", "items": [
                {"category": "金融投资", "text": "群友讨论股市。", "messageIds": [1]}]}
            saved = []
            with (patch.object(digest_module, "STATE", root / "state"),
                  patch.object(digest_module, "digest_state", return_value=None),
                  patch.object(digest_module, "save_digest_state", side_effect=lambda day, **fields: saved.append(fields)),
                  patch.object(digest_module, "load_config", return_value={}),
                  patch.object(digest_module, "fetch_messages", return_value=("茧房建筑师协会", messages)) as fetch,
                  patch.object(digest_module, "summarize", return_value=digest),
                  patch.object(digest_module, "render_png", side_effect=AssertionError("PNG generated")),
                  patch("sys.argv", ["daily-digest.py", "--date", "2026-12-01", "--dry-run"])):
                digest_module.main()
            fetch.assert_called_once_with({}, date(2026, 11, 30))
            view = saved[-1]["view"]
            self.assertEqual(view["sourceDate"], "2026-11-30")
            self.assertEqual(view["sections"], [{"category": "金融投资", "items": ["群友讨论股市。"]}])
            self.assertEqual(len(saved[-1]["textMessages"]), 1)
            self.assertFalse((root / "state").exists())

    def test_text_preserves_date_range_and_sections(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "daily_digest_text.txt"
            path.write_text("群聊日报 · $date\n$group · $count 条消息精选\n"
                            "消息时间从 $source_date 00:00 至 $date 00:00前（北京时间）$part\n\n"
                            "$sections\n\n依据群聊消息整理 · 投资和健康内容请自行核实\n",
                            encoding="utf-8")
            with patch.object(digest_module, "TEXT_TEMPLATE", path):
                messages = digest_module.format_text_messages(
                    date(2026, 11, 30), "茧房建筑师协会", 348,
                    {"headline": "仅用于其他版式的标题", "items": [
                        {"category": "金融投资", "text": "讨论股市。"},
                        {"category": "健康养生", "text": "讨论咖啡因。"}]})
        self.assertEqual(len(messages), 1)
        self.assertIn("茧房建筑师协会 · 348 条消息精选", messages[0])
        self.assertIn("消息时间从 2026-11-29 00:00 至 2026-11-30 00:00前（北京时间）", messages[0])
        self.assertIn("【金融投资】\n• 讨论股市。\n\n【健康养生】", messages[0])
        self.assertNotIn("仅用于其他版式的标题", messages[0])

    def test_text_template_can_be_edited_without_changing_script(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "daily_digest_text.txt"
            path.write_text("$date｜$group｜$count\n$sections\n", encoding="utf-8")
            with patch.object(digest_module, "TEXT_TEMPLATE", path):
                messages = digest_module.format_text_messages(
                    date(2026, 12, 1), "茧房建筑师协会", 1,
                    {"items": [{"category": "学习提升", "text": "讨论学习方法。"}]})
            self.assertEqual(messages, ["2026-12-01｜茧房建筑师协会｜1\n【学习提升】\n• 讨论学习方法。"])

    def test_active_group_retries_empty_summary(self):
        messages = [{"id": i, "at": "2026-11-30T10:00:00+08:00", "sender": "群友",
                     "type": "text", "content": "讨论"} for i in range(50)]
        answers = [
            {"headline": "空", "items": []},
            {"headline": "话题", "items": [
                {"category": "学习提升", "text": "群友讨论学习方法。", "messageIds": [1]}]},
        ]
        with patch.object(digest_module, "codex_summary", side_effect=answers) as summarize:
            result = digest_module.summarize(messages, Path("/tmp"))
        self.assertEqual(result["items"][0]["text"], "群友讨论学习方法。")
        self.assertEqual(summarize.call_count, 2)

    def test_long_digest_keeps_every_item_and_sends_json_text(self):
        items = [{"category": "金融投资", "text": f"第{i}条：" + "市场讨论" * 14}
                 for i in range(12)]
        messages = digest_module.format_text_messages(
            date(2026, 11, 30), "茧房建筑师协会", 346,
            {"headline": "今日话题", "items": items})
        self.assertGreater(len(messages), 1)
        self.assertTrue(all(len(message.encode("utf-8")) <= 1800 for message in messages))
        for item in items:
            self.assertEqual(sum(item["text"] in message for message in messages), 1)

        requests = []

        def capture(req, timeout):
            requests.append(req)
            return RelayResponse()

        config = {"WEWORK_RELAY_URL": "https://relay.example",
                  "WEWORK_RELAY_API_KEY": "key", "WEWORK_RELAY_TOUSER": "user"}
        with patch.object(digest_module.request, "urlopen", side_effect=capture):
            digest_module.send_text(config, date(2026, 11, 30), messages)

        self.assertEqual(len(requests), len(messages))
        for index, req in enumerate(requests):
            self.assertEqual(req.headers["Content-type"], "application/json")
            self.assertEqual(req.headers["Idempotency-key"], f"weibo-digest-text-2026-11-30-{index + 1}")
            self.assertEqual(json.loads(req.data), {"content": messages[index], "app": "", "touser": "user"})


if __name__ == "__main__":
    unittest.main()
