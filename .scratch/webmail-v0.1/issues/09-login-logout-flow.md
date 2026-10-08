# 09: Login/logout flow, auth guard, CSRF

**What to build:** A user can log in with real IMAP credentials, get a server-side session, land on /mail, and log out; unauthenticated requests are redirected.

**Blocked by:** 02 HTTP server, middleware, and htmx baseline, 06 Store scaffolding and user/session repositories, 07 IMAP client wrapper on go-imap/v2, 08 Session password vault (AES-GCM, key id)

**Status:** ready-for-agent

- [ ] POST /login validates CSRF, authenticates over IMAP, creates a session with the encrypted password, and redirects to /mail
- [ ] wrong credentials return a generic error and increment the rate-limit counter; session cookie is HttpOnly/Secure/SameSite=Lax
- [ ] auth-guard middleware loads the user and decrypted password into the request context; unauthenticated /mail redirects to /login
- [ ] POST /logout destroys the session server-side; integration test covers login to logout against the provided mail server
