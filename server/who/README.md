# Who

Who authenticates users, stores peppered password hashes and signs session identities.
[Scion](../access/README.md) owns action and delegation grants. Existing account
records can retain legacy permission fields. The application ignores those fields.

Members sign in with their username and password. Email, first and last names and
birthday are optional. A supplied email must be valid and unique. Birthdays use
`YYYY-MM-DD` without a time or timezone. Profile writes omit unchanged fields and
clear optional fields with an empty string. Only the member's profile and the
authorized People view show personal details. Chat and game pickers use usernames.

New passwords must have at least eight Unicode code points, including a decimal
digit and a punctuation character or symbol. Spaces do not count as special
characters. The maximum is 256 UTF-8 bytes. The same rules apply to invitations,
direct account creation and password changes. Sign-in still accepts existing
credentials, and editing other profile details requires no password change.

The private invitation ID stays in [Access](../access/README.md#member-invitations)
under the permanent account UUID. Profile updates cannot change it.

[Notification settings](../ntfy/README.md) belong to the private account record. Who returns them only through the dedicated settings endpoint. They stay out of account listings, ordinary profile responses and JWTs.

Run `go test ./who/... ./access/... ./web` from the server directory.
