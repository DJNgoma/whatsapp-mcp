import unittest
from unittest.mock import patch

import main


class InspectionTests(unittest.IsolatedAsyncioTestCase):
    async def test_mcp_read_tools(self):
        tools = {tool.name: tool for tool in await main.mcp.list_tools()}
        for name, op, args in [
            ("get_business_profile", "business", {"contact": "123456"}),
            ("get_privacy_settings", "privacy", {}),
            ("get_blocklist", "blocklist", {"limit": 2, "offset": 1}),
            ("inspect_group_invite", "invite", {"invite": "example123"}),
            ("get_profile_picture", "picture", {"contact_or_group": "123456"}),
            ("list_channels", "channels", {}),
            ("get_channel_info", "channel", {"channel": "123@newsletter"}),
            ("get_channel_messages", "posts", {"channel_jid": "123@newsletter", "before": 4}),
        ]:
            with self.subTest(name=name), patch("inspections._bridge_api_request") as request:
                self.assertTrue(tools[name].annotations.readOnlyHint)
                request.return_value = {"success": True, "data": {"format": "jpeg", "image": "YWJj"}}
                result = await main.mcp.call_tool(name, args)
                self.assertEqual(request.call_args.args[:2], ("POST", "inspect/" + op))
                if op == "picture":
                    self.assertEqual(result[0].mimeType, "image/jpeg")
                    self.assertEqual(result[0].data, "YWJj")
                else:
                    self.assertTrue(result[1]["success"])
