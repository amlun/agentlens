# Cursor transcript fixtures

`basic.jsonl` is synthetic test data shaped like Cursor Agent's local JSONL transcript: `role` and `message.content` records, `<user_query>` wrappers, assistant `tool_use` blocks, and `turn_ended` status records. It contains no real prompts, paths, or session data. The fixture omits metadata fields absent from the inspected local transcripts and has no tool outputs, so the parser must not infer tool success.
