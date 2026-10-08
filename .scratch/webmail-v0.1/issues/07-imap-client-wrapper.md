# 07: IMAP client wrapper on go-imap/v2

**What to build:** A thin wrapper around go-imap/v2 can dial, authenticate, and close a connection, so login and later features don't each re-implement the client.

**Blocked by:** 03 Dev environment: provided mail server and local Postgres

**Status:** ready-for-agent

- [ ] wrapper dials 993 TLS, sends LOGIN, and closes; surfaces friendly errors for bad host or credentials
- [ ] WordDecoder wired to go-message/charset; UnilateralDataHandler hook point defined
- [ ] integration test authenticates against the provided mail server for the three test accounts
