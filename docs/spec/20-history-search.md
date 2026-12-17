# History Parsing, Deduplication & Search Semantics

This specification defines how `zshireki` loads, decodes, deduplicates, and
filters Zsh history entries.

## History Source Resolution

1. If `-f` / `--history-file` is provided, read that exact path. If the file
   cannot be opened or read, fail with exit code `>= 2` and a diagnostic on
   `stderr`.
2. Otherwise, read `$HISTFILE` if non-empty.
3. Otherwise, expand and read `~/.zsh_history`.
4. When using the default `$HISTFILE` / `~/.zsh_history` path and the file
   does not exist (`ENOENT`), treat the history as empty (`0` entries) rather
   than aborting.

History MUST be read natively in Go. `zshireki` MUST NOT spawn `zsh`, `fc`,
or any external command to load history.

## Zsh History Formats

The parser MUST support all standard Zsh history representations in the same
file:

### 1. Plain Entries

Single-line commands terminated by `\n` (or `\r\n`):

```text
git status
ls -la
```

### 2. `EXTENDED_HISTORY` Entries

Prefixed with timestamp and elapsed duration in seconds:

```text
: <timestamp>:<duration>;<command>
```

Example:

```text
: 1712345678:0;docker compose up -d
: 1712345690:12;kubectl get pods -A
```

Parsing rules:

- Match prefix `:` followed by single space, unsigned decimal `<timestamp>`,
  `:`, optional whitespace + unsigned decimal `<duration>`, and `;`.
- Everything after the first `;` is the command text.
- Lines starting with `:` that do not match the header grammar (such as Zsh
  null-command idioms `: foo` or `: > file`) MUST be treated as plain
  commands, not silently dropped.

### 3. Multiline Continuations

Zsh serializes multiline commands by terminating intermediate physical lines
with a backslash immediately before the newline (`\\\n`):

```text
: 1712345700:0;for f in *.log; do\
  echo "$f"\
done
```

Zsh writes every newline inside a command as `\` + newline and never escapes
other backslashes, so a command typed with shell line continuations keeps its
own `\` right before the escape: `echo pnpm i -g \` + newline is stored as
`echo pnpm i -g \\` + newline. An entry that itself ends in backslashes gets
one padding space so it does not read as a continuation (zsh `Src/hist.c`,
`savehistfile` and `readhistline`).

Parsing rules (the same as zsh's reader):

- When a physical line ends with `\` before `\n`, whatever precedes it, strip
  exactly that one `\` and join the next physical line with a literal `\n`.
- Repeat across consecutive continuation lines until a physical line ends
  without a trailing backslash (or EOF is reached).
- When the entry's last line ends with spaces preceded by `\`, drop one
  trailing space (zsh's padding).
- Preserve all indentation and internal whitespace on continued lines.

### 4. Zsh Metafication Decoding

Zsh stores bytes that collide with internal shell tokens (`0x00`, `0x83`–`0xa2`,
etc.) using Metafication: a `Meta` marker byte (`0x83`) followed by
`original_byte ^ 0x20`.

**Decoding Order Invariant**:

Unmetafication MUST run on raw file bytes **before** UTF-8 decoding or string
splitting on Unicode characters. Because UTF-8 multibyte sequences (such as
CJK characters and emoji) routinely contain bytes in `0x83`–`0xa2`, decoding
UTF-8 first corrupts characters permanently.

**Bad-Byte Tolerance**:

History files often accumulate partial writes or legacy non-UTF-8 bytes:

- A stray `0x83` at EOF (missing following byte) MUST NOT panic or abort
  parsing; preserve or safely discard the lone marker and continue.
- Invalid UTF-8 byte sequences inside an entry MUST NOT abort parsing of the
  file or crash highlighting/rendering; sanitize or tolerate invalid bytes
  without losing subsequent entries.

## Normalization, Ordering & Deduplication

After parsing all records in file order:

1. **Line terminator stripping**: remove only the record's trailing `\n` (or
   `\r\n`). Preserve all internal newlines, leading spaces, trailing spaces,
   and indentation verbatim.
2. **Empty entry filtering**: skip records whose text is empty (`""`) after
   stripping the trailing line terminator.
3. **Reverse chronological order**: index `0` is the newest entry (nearest EOF
   in the history file); later indices are progressively older.
4. **Exact deduplication (keep newest)**: compare entries by exact byte/string
   equality after step 1. When duplicates exist, retain only the most recent
   occurrence and discard older duplicates.

Example (file order oldest -> newest):

```text
git status
echo "hello"
  echo "hello"
git status
```

Resulting candidate list (newest -> oldest):

1. `"git status"`
2. `"  echo \"hello\""`
3. `"echo \"hello\""`

Notice `"echo \"hello\""` and `"  echo \"hello\""` remain distinct because
internal and leading whitespace is preserved verbatim.

## Search & Filter Semantics

### Query Tokenization

Split the query string on whitespace into zero or more non-empty terms
(`strings.Fields` semantics):

- Empty or whitespace-only query -> matches every deduplicated entry in
  reverse chronological order.
- Non-empty query `t1 t2 ... tk` -> matches an entry iff **every** term `ti`
  appears as a case-insensitive substring anywhere in the entry, in **any**
  order.

### Matching Examples

Given candidate `kubectl -n prod logs deploy/api --tail=200`:

| Query | Matches? | Reason |
| --- | --- | --- |
| `""` | Yes | Empty query matches all entries |
| `kubectl prod` | Yes | Both tokens present |
| `TAIL PROD` | Yes | Case-insensitive, order-independent AND |
| `prod staging` | No | `staging` absent |

### Match Span Reporting

For every matching candidate (when the query is non-empty), the search layer
identifies all case-insensitive occurrences of each query term as byte
intervals `[start, end)` relative to the raw command string so the renderer
can highlight matches accurately. Overlapping or adjacent intervals are merged
into sorted disjoint spans prior to rendering.

## Performance Budgets

Measured on 100,000 raw history entries on commodity developer hardware:

| Operation | Target Budget |
| --- | --- |
| Cold startup (read + unmetafy + parse + dedup + first paint) | `< 100 ms` |
| Incremental filter per keystroke (100k entries) | `< 20 ms` |
