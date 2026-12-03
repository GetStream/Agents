The user a backend acts for is the `user_id` claim of the token it signs, and nothing reads a header for it any more (#2950). Go has no code left that mints a token for a proxy to read a user from. Two SDKs still do, and nothing calls it:

- Ruby: `Backend#proxy_token` in `backend.rb`. Delete it.
- JS: the private `Backend.proxyToken` in `backend.ts`. Delete it.
