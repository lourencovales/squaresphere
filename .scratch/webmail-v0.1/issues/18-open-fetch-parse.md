# 18: Message open fetch and streaming parse

**What to build:** Opening a message fetches only the needed parts and parses them with a streaming walk, so large messages don't blow memory.

**Blocked by:** 16 Incremental sync: CHANGEDSINCE and flags

**Status:** ready-for-agent

- [ ] one UID FETCH (BODY.PEEK[HEADER] + the text part from BODYSTRUCTURE + FLAGS) with a partial-slice cap (~1MB) and truncation flag
- [ ] go-message CreateReader streaming walk; message model with decoded headers, plain body, raw html body, attachments meta, inline cid map, truncation and mime errors
- [ ] no whole-message buffering beyond the config limit; integration test opens corpus messages
