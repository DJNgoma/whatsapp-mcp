import sqlite3
import tempfile
import unittest
from contextlib import closing
from pathlib import Path
from unittest.mock import patch

import whatsapp


class ChatPreviewTests(unittest.TestCase):
    def test_preview_is_optional_for_both_chat_queries(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "messages.db"
            with closing(sqlite3.connect(path)) as db:
                db.executescript("""
                    CREATE TABLE chats(jid, name, last_message_time);
                    CREATE TABLE messages(chat_jid, timestamp, content, sender, is_from_me);
                    INSERT INTO chats VALUES ('fixture', 'Test', '2026-12-21T00:00:00');
                    INSERT INTO messages VALUES ('fixture', '2026-12-21T00:00:00', 'hello', 'sender', 1);
                """)
            with patch.object(whatsapp, "MESSAGES_DB_PATH", str(path)):
                for enabled in (False, True):
                    chats = whatsapp.list_chats(include_last_message=enabled)
                    self.assertEqual(len(chats), 1)
                    for chat in (chats[0], whatsapp.get_chat("fixture", enabled)):
                        self.assertEqual(chat.jid, "fixture")
                        self.assertEqual(
                            (chat.last_message, chat.last_sender, chat.last_is_from_me),
                            ("hello", "sender", 1) if enabled else (None, None, None),
                        )

    def test_preview_does_not_change_page_membership(self):
        import main
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "messages.db"
            with closing(sqlite3.connect(path)) as db:
                db.executescript("""
                    CREATE TABLE chats(jid, name, last_message_time);
                    CREATE TABLE messages(chat_jid, timestamp, content, sender, is_from_me);
                    INSERT INTO chats VALUES ('a', 'Test', '2026-12-21T00:00:00'),
                         ('b', 'Test', '2026-12-21T00:00:00'), ('c', 'Test', NULL);
                    INSERT INTO messages VALUES ('a', '2026-12-21T00:00:00', 'first', 's', 1),
                         ('a', '2026-12-21T00:00:00', 'second', 's', 0);
                """)
            with patch.object(whatsapp, "MESSAGES_DB_PATH", str(path)):
                for enabled in (False, True):
                    for sort in ("last_active", "name"):
                        pages = [
                            main.list_chats(query="Test", limit=1, page=i,
                                            include_last_message=enabled, sort_by=sort)
                            for i in range(3)
                        ]
                        self.assertEqual([p[0]["jid"] for p in pages], ["a", "b", "c"])
                        for page in pages:
                            self.assertEqual(main.get_chat(page[0]["jid"], enabled), page[0])
                        self.assertEqual(pages[0][0]["last_message"], "second" if enabled else None)
                        self.assertIsNone(pages[2][0]["last_message"])

    def test_database_failure_is_not_an_empty_chat_result(self):
        with patch.object(whatsapp, "MESSAGES_DB_PATH", ":memory:"):
            for enabled in (True, False):
                with self.assertRaisesRegex(RuntimeError, "chat lookup failed"):
                    whatsapp.list_chats(include_last_message=enabled)
                with self.assertRaisesRegex(RuntimeError, "chat lookup failed"):
                    whatsapp.get_chat("fixture", enabled)
