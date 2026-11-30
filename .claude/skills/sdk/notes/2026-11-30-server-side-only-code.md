Swift's `AgentsError.isServerSideOnly` is now true only for a 403 whose code is `server_side_only`, which is what the router answers a device for a server-side operation (`refuseClientSide`) or a server-side field (`refuseServerSideFields`). It used to be true for any 403, and the router also answers 403 for a suspended account (`account_suspended`), a tier limit (`tier_limit_reached`) and an app that admits no guests (`forbidden`), none of which a backend would get past either.

Kotlin's `AgentsException.isServerSideOnly` and Dart's `isServerSideOnly` (`lib/src/core/errors.dart`) still read only the status, and need the code check too. Kotlin's doc says the guest refusal counts; it no longer should.

The Go SDK is server-side, so there is nothing to follow there.
