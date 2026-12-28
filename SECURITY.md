# Security

Please report a security problem privately, not in an open issue: [report a vulnerability](https://github.com/4nonX/keeptrack/security/advisories/new) on GitHub. Say which version you use and how to make the problem happen.

Fixes go into the newest version, so please update to that one first.

## What counts

- Creating the first account without the setup code from the server's log
- Reading or changing a library without being signed in, or with a connection code that was removed
- Reading or changing the library, connected services or settings of another person on the same server, also as its owner
- Making the server read addresses on its own network while `KEEPTRACK_ALLOW_PRIVATE_ADDRESSES` is `false`
- A web page that gets more out of the extension than it should, such as the connection code or other tabs
- Leaking the access tokens of connected services

The database holds the connection codes and the access tokens of connected services in readable form, so that Settings can show a code again and services stay connected. Keep the database and its dumps private. The backup from Settings contains neither.

A server that is reachable from the internet without HTTPS is not a problem in KeepTrack itself. The [installation](README.md#install) explains how to add it.
