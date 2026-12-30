# Who

Who authenticates users, stores peppered password hashes and signs session identities.
[Scion](../access/README.md) owns action and delegation grants. Existing account
records can retain legacy permission fields. The application ignores those fields.

[Notification settings](../ntfy/README.md) belong to the private account record. Who returns them only through the dedicated settings endpoint. They stay out of account listings, ordinary profile responses and JWTs.

Run `go test ./who/... ./access/... ./web` from the server directory.
