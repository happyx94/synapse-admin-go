# Changelog

Notable changes to synapse-admin-go. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Changed

- Docs: `Users.All`, `Users.AllMedia` and `Rooms.All` page by offset, so deleting while paging skips
  items. Each now says so and shows the collect-then-delete pattern.

## [0.10.0] - 2026-12-30

### Added

- `Users.LoginAs` gets an access token for a local user, with an optional expiry. No device is
  created.
- `Users.SentInviteCount` and `Users.CumulativeJoinedRoomCount` (Synapse 1.122+).
- `ListUsersOptions.OnlyDeactivated`.
- `Media.QuarantineChanges` and `Media.AllQuarantineChanges` read the quarantine change feed (Synapse
  1.152+). The `quarantined` flag is read as a boolean or 0/1, since SQLite servers send numbers.

## [0.9.0] - 2026-12-29

### Added

- Rooms: `Messages` / `AllMessages`, `EventContext`, `TimestampToEvent`, `ForwardExtremities` /
  `DeleteForwardExtremities`, and `Hierarchy` / `AllHierarchy` (Synapse 1.142+).
- Users: `Pushers`, `AccountData`, `Memberships`, `Device`, `CreateDevice`, `SetDeviceDisplayName`
  and `DeleteDevices`.
- `RegisterWithSharedSecret`, also as a package-level function that needs no admin token, so it can
  create the first admin on a new server. Not available when Synapse uses Matrix Authentication
  Service.

## [0.8.0] - 2026-12-29

### Added

- `Users.SetSuspended`.
- `Users.Redact` and `Users.RedactStatus`, with an optional time window (Synapse 1.157+; older servers
  ignore it and redact everything).
- `Users.RatelimitOverride`, `SetRatelimitOverride` and `DeleteRatelimitOverride`. No override comes
  back as nil, so it can't be mixed up with 0/0.
- `Users.FindByThreepid` and `Users.FindByExternalID`.
- `Rooms.FetchEvent` returns any event as raw JSON.
- `Statistics` service: `UsersMedia` / `AllUsersMedia` and `LargestRooms` (Postgres only).
- `ScheduledTasks` service: `List` with action, resource, status and time filters (Synapse 1.130+).

## [0.7.0] - 2026-12-27

### Added

- `Federation` service: `ListDestinations` / `AllDestinations`, `GetDestination`,
  `ListDestinationRooms` / `AllDestinationRooms` and `ResetConnection`. Synapse marks this admin API
  as experimental.
- `Destination.Failing()`.
- `ErrEmptyDestination`, returned before any request.

## [0.6.0] - 2026-12-27

### Changed

- `Rooms.JoinUser` takes optional `via` servers. Adding a parameter changes the method's type, so code
  that stores `JoinUser` in a typed func variable or an interface needs updating. Plain calls still
  compile.
- `JoinSelf` and `JoinUser` drop empty `via` entries.

## [0.5.0] - 2026-12-27

### Added

- `EventReports` lists, reads and deletes reports against events; `Get` also returns the reported
  event.
- `UserReports` does the same for reports against users (Synapse 1.152+).
- `All` iterators for both. Synapse pages these by offset, so collect IDs before deleting in a loop.

### Changed

- A bad reason or score value in a report is dropped instead of failing the whole page.

## [0.4.0] - 2026-12-27

### Added

- `Rooms.Upgrade`, through the client API as the token's user, and
  `UpgradeRoomRequest.AdditionalCreators` for room version 12.
- `Rooms.JoinSelf`, `Server.RoomVersions`, `Client.WhoAmI` and `ErrCodeUnsupportedRoomVersion`.

## [0.3.0] - 2026-12-26

### Added

- `PurgeStatus.Done` and the `PurgeStatusActive`, `PurgeStatusComplete` and `PurgeStatusFailed`
  constants.

### Changed

- `PurgeHistory` returns an error without calling Synapse unless exactly one of `PurgeUpToEventID` and
  a positive `PurgeUpToTS` is set.

### Fixed

- Docs: `event_resign` needs Synapse 1.152 or newer, not 1.159.

## [0.2.0] - 2026-12-26

### Added

- `BackgroundUpdates.StartEventResign` (Synapse 1.152+).
- `WithMaxResponseBytes`.

### Changed

- Responses over 32 MiB fail with `ErrResponseTooLarge` instead of being cut off.
- `New` rejects base URLs with a query, fragment or username/password, and its errors no longer repeat
  the URL.
- `Do` accepts a path that already has a query string.

### Fixed

- `Retry-After` is read as an HTTP date as well as seconds, and a huge `retry_after_ms` no longer
  overflows.
- Error bodies are cut on a UTF-8 boundary and invalid bytes are replaced.

## [0.1.0] - 2026-12-26

First release: a typed Go client for the Synapse admin API covering users, rooms, media, registration
tokens, background updates and server notices. Standard library only, Go 1.23+.

[Unreleased]: https://github.com/happyx94/synapse-admin-go/compare/v0.10.0...HEAD
[0.10.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/happyx94/synapse-admin-go/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/happyx94/synapse-admin-go/releases/tag/v0.1.0
