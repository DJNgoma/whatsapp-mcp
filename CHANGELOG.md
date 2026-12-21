# Changelog

## Unreleased

- Add read-only business profile, privacy, blocklist, group invitation, profile photo and channel tools.
- Keep chat lists and individual chat results available with previews disabled. Select a single preview when timestamps tie and keep pagination stable.

## 2026-12-21

- Read interactive business messages, native-flow labels, lists, buttons, templates and selections in live events and synced history. Legacy templates without rendered text can show only the substitution values WhatsApp supplied.
- Quote visible business text with the original sender and message ID. Interactive controls and earlier quoted messages stay out of the new quote. Existing confirmation checks still apply.
- Skip view-once content by default. The per-profile `--save-view-once` flag retains available content locally and attempts media downloads. **Privacy warning** — saved copies can outlive the sender’s intended viewing window and remain accessible after the flag is disabled. See [view-once privacy](README.md#view-once-privacy).
- Report the active retention setting through `bridge_status`.
- Update whatsmeow to [6986d8707c02](https://github.com/tulir/whatsmeow/commit/6986d8707c02) for spoiler and bot-forwarded wrappers, pairing-code refresh handling, media fixes and protocol updates.
