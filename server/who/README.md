# Who

Who authenticates users, stores peppered password hashes and signs session identities.
[Scion](../access/README.md) owns action and delegation grants. Existing account
records can retain legacy permission fields. The application ignores those fields.

Run `go test ./who/... ./access/... ./web` from the server directory.
