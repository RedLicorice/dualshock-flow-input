#!/usr/bin/env python3 -I
"""Writes what you typed in your agent sessions to one plain-text file, as material for `flowtrain -user`.

Reads only the `session_message` table of the OpenCode database (read-only; the tables with credentials are never
touched). Keeps messages you wrote; drops dispatches between agents, pasted logs and code, links and paths.

    deploy/sessions-text.py [out.txt]

Paths come from the environment: OPENCODE_DB (default ~/.local/share/opencode/opencode.db) and FLOW_VOCAB (the output,
default ~/.local/share/flow/vocab.txt, mode 0600). The file holds your own words: keep it out of every repo.
"""
import json
import os
import re
import sqlite3
import sys

DB = os.environ.get("OPENCODE_DB") or os.path.expanduser("~/.local/share/opencode/opencode.db")
OUT = (sys.argv[1] if len(sys.argv) > 1 else None) or os.environ.get("FLOW_VOCAB") or os.path.expanduser("~/.local/share/flow/vocab.txt")

# Messages that are not you: agents dispatching each other, loop prompts, pasted context.
NOT_YOU = ("You are a subagent", "[router]", "Continue worki", '"Reply with ex', '"Quote verbati', "[pasted-contex",
           "# Autonomous loop", "Another Claude ses", "This session is be", "Comment on this fr", "<", "[Image", "Result of",
           "You're trading", "Rules (CLAUDE.md")
MAX_LEN = 3000  # longer than this is mostly a paste (agent answers, design notes), not typing

fence = re.compile(r"```.*?```", re.S)
pasted = re.compile(r"<pasted_content[^>]*>.*?</pasted_content[^>]*>", re.S)
tags = re.compile(r"<[^>]{1,200}>")
url = re.compile(r"\S*://\S*")
junk_word = re.compile(r"\S*[/\\@=_{}\[\]|#$%*~^]\S*")  # paths, flags, identifiers, code


def clean(text: str) -> str:
    text = pasted.sub(" ", text)
    text = fence.sub(" ", text)
    text = tags.sub(" ", text)
    text = url.sub(" ", text)
    text = junk_word.sub(" ", text)
    return re.sub(r"[ \t]+", " ", text).strip()


def main() -> None:
    db = sqlite3.connect("file:" + DB + "?mode=ro", uri=True)
    rows = db.execute("select data from session_message where type='user' order by time_created")
    msgs = chars = 0
    os.makedirs(os.path.dirname(OUT) or ".", exist_ok=True)
    fd = os.open(OUT, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        for (data,) in rows:
            try:
                text = json.loads(data).get("text")
            except ValueError:
                continue
            if not isinstance(text, str) or len(text) > MAX_LEN or text.lstrip().startswith(NOT_YOU):
                continue
            text = clean(text)
            if len(text) < 3:
                continue
            f.write(text + "\n\n")
            msgs += 1
            chars += len(text)
    print(f"{msgs} messages, {chars} characters -> {OUT}")


main()
