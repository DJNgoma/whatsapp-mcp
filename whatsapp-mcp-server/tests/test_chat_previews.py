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
