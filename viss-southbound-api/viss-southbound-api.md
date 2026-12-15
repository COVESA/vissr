# VISS Southbound API Specification

| | |
|---|---|
| **Version** | 1.1.0 |
| **Status** | Draft, derived from the VISSR reference implementation (release v3.3.0), with the deviations D2-D4, D6, D7, D9-D12 and D14-D18 of that release corrected, and D13 corrected for all state storages but Apache IoTDB, see [Annex B](#annex-b-implementation-notes-and-known-deviations-in-v330-informative) |
| **Copyright** | (C) 2026 Ford Motor Company. Licensed under the license in the LICENSE file of this repository. |

## Contents

1. [Introduction](#1-introduction)
2. [Architecture and design rationale](#2-architecture-and-design-rationale)
3. [Common definitions](#3-common-definitions)
4. [State storage interface](#4-state-storage-interface)
5. [Feeder registration interface](#5-feeder-registration-interface)
6. [Server-feeder channel](#6-server-feeder-channel)
7. [Behavioral requirements](#7-behavioral-requirements)
8. [Guidelines](#8-guidelines-informative)
9. [Versioning and extensibility](#9-versioning-and-extensibility)
- [Annex A: Message summary](#annex-a-message-summary-normative)
- [Annex B: Implementation notes and known deviations in v3.3.0](#annex-b-implementation-notes-and-known-deviations-in-v330-informative)

---

## 1. Introduction

### 1.1 Purpose

The VISSR tech stack consists of clients, a server, one or more feeders, and a state storage.
The API between a client and the server is defined by the
[VISS specification](https://github.com/COVESA/vehicle-information-service-specification).
This document defines the **southbound API**: the interface between the server and the software components that
sit between the server and the vehicle, i.e. the **feeder(s)** and the **state storage**.

The southbound API consists of three interfaces:

| Part | Between | Transport | Defined in |
|------|---------|-----------|-----------|
| State storage interface | server and state storage, feeder and state storage | the database's own client protocol | [section 4](#4-state-storage-interface) |
| Feeder registration interface | feeder and server | Unix domain socket (UDS) | [section 5](#5-feeder-registration-interface) |
| Server-feeder channel | server and feeder | Unix domain socket (UDS) | [section 6](#6-server-feeder-channel) |

**Who should read what.** There are two ways to connect the VISSR tech stack to a vehicle system, and the one that is chosen
decides how much of this document is relevant.

| If you ... | then ... |
|------------|----------|
| implement a **complete feeder**, or another component on the southbound side (a state storage adapter, a server side component) | the **entire document** is relevant. Chapters 3-7 are normative, chapter 8 contains guidelines. |
| use the **feeder template `feederv4`** and implement **only the vehicle client**, the part that talks to the vehicle's own interface (CAN, FlexRay, Ethernet, ...) | read [section 8.4.1](#841-vehicle-client-interface-implementation). It is normative for you, and it contains what you need to implement the vehicle client; it refers to other sections for background only. The rest of the document describes what the template already does, and may be regarded as informative. [Chapter 2](#2-architecture-and-design-rationale) gives the overview if you want to know the context. |

The second alternative is the shortest path to a working stack, as the template already realizes everything in chapters 3-7:
the registration, the channel to the server, the state storage writes, the triggers, the scope handling and the
conversion between the vehicle and VSS data domains.

### 1.2 Scope of version 1.1.0

Version 1.1.0 specifies the interface as it is realized by the VISSR server and the VISSR feeder template
`feeder/feeder-template/feederv4`, for the VISS **Data** information type, that is signal values that are read, written
and subscribed to.
It also specifies the interface between the feeder template and the *vehicle client* that a developer adds to it
([section 8.4.1](#841-vehicle-client-interface-implementation)).
The following are out of scope for 1.1.0:

- The northbound API and the VISSR server internals, except where they are visible on the southbound side.
- The interface between a vehicle client, or a feeder, and the underlying vehicle system (CAN, FlexRay, Ethernet, etc.), which is OEM specific.
- The conversion of data between the vehicle domain and the VSS domain, which is internal to a feeder
  (see [section 8.5](#85-data-conversion)).
- Remote invocation of vehicle services (the `invoke` action), which is reserved for a later version
  (see [section 9](#9-versioning-and-extensibility)).
- File transfer, and access control (the access token server and the consent framework).

### 1.3 Conventions

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY",
and "OPTIONAL" are to be interpreted as described in [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) and
[RFC 8174](https://www.rfc-editor.org/rfc/rfc8174) when, and only when, they appear in all capitals.

Sections are **normative** unless marked *informative*. Section 8 (Guidelines) and the annex on implementation
notes (Annex B) are informative, with the exception of [section 8.4.1](#841-vehicle-client-interface-implementation),
which is normative for those who implement a vehicle client for the feeder template.

JSON examples are formatted for readability; on the wire a message is a single line, see [section 3.5](#35-message-framing).

### 1.4 Terminology

| Term | Meaning |
|------|---------|
| **Server** | The VISSR server. The part that is visible on the southbound side is the *service manager* (`serviceMgr`). |
| **Feeder** | A software component that moves data between the vehicle's native data domain and the VSS domain, using the state storage and the server-feeder channel. |
| **Feeder template** | The VISSR feeder `feeder/feeder-template/feederv4`. It is a complete feeder, except that the connection to the vehicle is simulated, and that part is meant to be replaced. |
| **Vehicle client** | The part of a feeder that exchanges data with the vehicle's own interface (CAN, FlexRay, ...). In the feeder template it is the only vehicle specific part, see [section 8.4.1](#841-vehicle-client-interface-implementation). |
| **State storage** | A database that holds the latest value of every signal, together with the time it was written. Also called data store. |
| **Signal** | A leaf node in a VSS (or other HIM) tree, identified by its dot-separated path. |
| **Datapoint** | A value and the timestamp of that value, see [section 3.3](#33-datapoint). |
| **Scope** | The set of signals that a feeder is responsible for, see [section 5.4](#54-feeder-scope). |
| **Trigger** | A message from a feeder to the server telling that a signal in the state storage has been updated, see [section 6.5](#65-feeder-to-server-subscription-trigger). |
| **Notification list** | The paths for which a feeder has been asked to send triggers. |

---

## 2. Architecture and design rationale

### 2.1 Components and data paths

```
  +---------+   VISS API    +----------------+                     +-----------+
  | Clients |<------------->|     Server     |                     |  Vehicle  |
  +---------+  (northbound) | (service mgr)  |                     |  system   |
                            +----------------+                     +-----------+
                              |   ^      | ^                             ^
          (1) read datapoint  |   |      | |                             |
              (Get, Subscribe)|   |      | | (4) trigger                 | vehicle
                              v   |      | |     (feeder --> server)     | interface
                      +---------------+  | |                             |
                      | State storage |  | | (3) Set                     |
                      +---------------+  | |     (server --> feeder)     |
                              ^          v |                             v
                              |      +------------+                      |
                              +------|   Feeder   |<---------------------+
                (2) write datapoint  +------------+
                                          ^
                    (0) register: feeder --+--> server, socket feederReg.sock
```

Paths (3) and (4) are two directions of one UDS connection, the server-feeder channel.
Path (0) is a separate UDS connection, used before the channel is created.
There are the following data paths, which are separate by design:

1. **Read path (Get and Subscribe).** The server reads signal values from the **state storage**. It never asks a
   feeder for a value, and the vehicle system is not involved when a client reads.
2. **Write path from the vehicle (state update).** The feeder writes the latest value, and timestamp, of each signal
   that it manages into the **state storage** whenever it receives new data from the vehicle.
3. **Set path.** The server sends the data of a client **Set** request **directly to the feeder(s)** over UDS.
   It does not go through the state storage.
4. **Trigger path.** After the feeder has written a signal to the state storage, it MAY send a **trigger** to the server over
   the same UDS connection, so that the server immediately can act on the new value.
   Whether a trigger is sent for a signal is decided by the server. When a client creates a subscription that needs triggers
   (`range`, `change` or `curvelog` filter) the server sends a `subscribe` command, with the signal paths, to the feeder over the UDS connection.
   The feeder keeps these paths in a *notification list* and sends a trigger only for a written signal that is on the list.
   When the subscription ends the server sends an `unsubscribe` command and the paths are removed from the list.
   The feeder never decides on its own to send triggers, and a signal that is not on the list is written to the state storage without a trigger
   (see [section 6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement)).

Before any of this can take place, a feeder **registers** with the server (path 0) so that the server knows which UDS
connection to use.

### 2.2 Design rationale

**The state storage decouples the server from the feeder.**
Feeders keep the state storage updated with the latest available value of each signal.
For all client Get and Subscribe requests the server reads what is in the state storage, so the underlying vehicle
system is never required to provide a value at the instant a client asks for it.
For subscriptions it also means that the set of event conditions available to a client (e.g. the `range`, `change`
and `curvelog` filters of VISS) can be richer than what the vehicle system itself supports, because the server
evaluates them on the values in the state storage.

**Set requests bypass the state storage.**
A Set request is delivered by the server directly to the feeder over a UDS connection.
The alternative would have been that the server writes the requested value to the state storage and that the feeder
reads it from there. That would add latency, because the feeder would have to either poll the state storage or
be notified by it, while a direct UDS write reaches the feeder immediately.
The state storage then holds only what the vehicle reports (the *actual* value), never the value that a client
*requested*. The effect of a Set becomes visible to clients only when the vehicle has acted on it and the feeder
has written the resulting value to the state storage.

**The feeder triggers the server instead of the server polling.**
When the server must act on a change of a signal (the `range`, `change` and `curvelog` subscription filters),
it needs to know when the value has changed. Without help from the feeder the server must poll the state storage
at an interval short enough to meet the needed time resolution,
even though the signal may change rarely. That cost is paid whether or not there is any change.
The interface therefore contains primitives for the feeder to send a **trigger** to the server right after it has written
the signal to the state storage, and for the server to tell the feeder for which signals it wants triggers.
The latter keeps the traffic down: a signal that no subscription needs triggers for causes no message from the feeder. The server can then evaluate the filters on the new value immediately and does
not need to poll. This is particularly effective for signals that are written to the state storage with long
intervals between the writes.
Triggers are optional and a feeder that does not support them is still fully functional;
the server then falls back to polling ([section 7.4](#74-subscription-evaluation-and-polling-fallback)).

**The feeder is the UDS listener, the server is the connecting party.**
The server is the long-lived component, it owns the registration socket and it decides which socket file a feeder shall
listen on. A feeder can therefore be started, stopped and restarted independently of the server, and re-register,
without the server needing to know its address in advance.

**Several feeders can serve one server.**
Each feeder registers with a unique name and is responsible for a *scope* of the signal tree(s), e.g. `Vehicle` for
one feeder and `Trailer1` for another one in a truck-trailer combination.
The server does not keep track of which feeder is responsible for which signal, it sends each Set request to all registered
feeders and each feeder decides whether the signal is in its scope ([section 7.1](#71-set)).

**One state storage, several implementations.**
The state storage is accessed by the server through a small abstraction (two operations, Get and Set)
so that the database technology can be selected at startup without any change to the server logic, see [section 4](#4-state-storage-interface).

---

## 3. Common definitions

### 3.1 Signal paths

A signal is identified by its full path from the root node, with `.` as delimiter, e.g. `Vehicle.Speed`.
The path is case sensitive.

The southbound API contains **no wildcards and no path lists with unresolved elements**. The server resolves
any wildcard or path filter of the client request against its tree(s) and then addresses each signal separately
with its full path.
Paths in the state storage and in the messages on the UDS connections are in the dot-delimited form, never the
slash-delimited form that a client may use in e.g. an HTTP URL.

### 3.2 Root name and tree

The first path segment is the *root name*, and it identifies the tree that the signal belongs to,
e.g. `Vehicle` or `Trailer1`.

### 3.3 Datapoint

A datapoint is a JSON object with exactly two string members:

```json
{"value": "50", "ts": "2026-12-14T10:18:34.749Z"}
```

| Member | Type | Description |
|--------|------|-------------|
| `value` | string | The value of the signal. See [section 3.4](#34-values). |
| `ts` | string | The time when the value was written to the state storage, see below. |

The `ts` string MUST be a UTC timestamp in the [RFC 3339](https://www.rfc-editor.org/rfc/rfc3339) format
`YYYY-MM-DDThh:mm:ss[.f...]Z`, with the designator `Z`.
A writer SHOULD give it millisecond resolution, `YYYY-MM-DDThh:mm:ss.sssZ`. The reference implementation produces
millisecond resolution but omits trailing zeros of the fraction, so a reader MUST accept any number of fraction digits
(e.g. `2026-12-14T10:18:34.7Z` and `2026-12-14T10:18:34Z`), and MUST compare timestamps by time, not as strings
(a string comparison is only valid for the question "is it the same timestamp as before?").
The timestamp is set by the **writer** of the datapoint (the feeder), at the time of writing.

### 3.4 Values

The `value` member is always a **string**, whatever the VSS datatype of the signal is.

| VSS datatype | Representation in `value` | Example |
|--------------|---------------------------|---------|
| integer and floating point types | decimal number | `"50"`, `"-3.25"` |
| boolean | `"true"` or `"false"` | `"true"` |
| string | the string | `"Hello"` |
| enumerated (as defined by the vehicle domain) | the VSS representation, after conversion | `"LOCK"` |

The representation of arrays and structs in the `value` string is not defined in this version, other than that it is a string.
The reference implementation uses a JSON text, e.g. `["118","95","75"]` or `{"lat":"1.0","lon":"2.0"}`.
Such a value MUST be escaped when it is put into a JSON message.

#### 3.4.1 In-line error values

When a value cannot be provided for a signal, the `value` member holds an *in-line error* instead of a value,
following the [VISS in-line error reporting](https://github.com/COVESA/vehicle-information-service-specification)
convention: the prefix `viss-inline:` followed by an error tag.
The following in-line errors are used on the southbound side.

| Value | Written by | Meaning |
|-------|-----------|---------|
| `viss-inline:Data-not-available` | server (as the result of a Get) | The state storage has no datapoint for the path. |
| `viss-inline:Database-error` | server (as the result of a Get) | The state storage could not be accessed, e.g. the connection is lost or the query failed. |
| `viss-inline:Data-conversion-failed` | feeder (to the state storage) | A datapoint was received, but could not be converted between the vehicle and VSS domains. |

The prefix `viss-inline:` MUST NOT be used in any ordinary value.
`viss-inline:Data-conversion-failed` and `viss-inline:Database-error` are VISSR extensions of the convention, they are not defined by the VISS specification.
A server MUST pass an in-line error value on to the client as it is, and MUST treat a datapoint with an in-line error
value as having no usable value in any filter evaluation.

### 3.5 Message framing

All messages on the two UDS interfaces are JSON objects, UTF-8 encoded.

- **Registration interface** ([section 5](#5-feeder-registration-interface)): one request and one response per connection.
  A message is the whole content of one `write`, it MUST NOT be longer than **512 bytes**, and it is not terminated by a delimiter.
- **Server-feeder channel** ([section 6](#6-server-feeder-channel)): a persistent byte stream carrying a sequence of messages.
  **Each message MUST be terminated by a single line feed character (`0x0A`)**, and a message MUST NOT contain any
  other line feed character; a JSON serialization never does, as a line feed in a string is escaped as `\n`.
  The receiver MUST split the stream on `0x0A`, and MUST NOT assume that one `read` returns exactly one message:
  a stream socket may deliver several messages concatenated, or a message in parts.
  The receiver MUST ignore empty lines.
  A receiver MUST support messages of at least 1 MiB (1048576 bytes), and MAY discard a longer message.

The sender of a message MUST create a message that is valid JSON. A receiver that gets a message that is not valid JSON,
or lacks a mandatory member, MUST discard it and continue to process the following messages; it MUST NOT terminate or
close the connection because of it.
A receiver MUST ignore members that it does not know (see [section 9](#9-versioning-and-extensibility)).

### 3.6 Unix domain sockets

All UDS connections are of type `SOCK_STREAM`. The socket files reside in a directory that both the
server and the feeders have access to, by default `/var/tmp/vissv2/`.
The socket file of the registration interface is `/var/tmp/vissv2/feederReg.sock`.
Names of socket files for the other interfaces are described in the respective sections, and in [section 8.1](#81-socket-file-names-and-locations).

---

## 4. State storage interface

### 4.1 Role

The state storage holds, for every signal, the latest datapoint ([section 3.3](#33-datapoint)).
It is **written by the feeder(s)** and **read by the server**.
There is exactly one state storage per server, selected when the server and the feeder(s) are started,
and the server and all feeders MUST be configured to use the same one, at the same location.

The state storage is a *latest-value* store. Time series (curve logging) are not stored in it, the server buffers
them itself.

### 4.2 Abstraction in the server

To let different database technologies be used, the server accesses the state storage only through an abstraction with
two operations. Each database technology is supported by an *adapter* that implements them.
The abstraction is the `StorageBackend` interface in `server/vissv2server/serviceMgr/storage_backend.go`.

| Operation | Input | Result | Description |
|-----------|-------|--------|-------------|
| `Get(path)` | signal path | datapoint as a JSON string | Returns the latest datapoint of the signal. |
| `Set(path, value)` | signal path, value | timestamp, or empty string on failure | Requests that the signal is set to `value`. |

**Get.**
The result MUST be a JSON object string of the form `{"value":"...", "ts":"..."}` ([section 3.3](#33-datapoint)),
as the server passes it on to the client.
- If the state storage has no datapoint for the path, `Get` MUST return a datapoint whose `value` is
  `viss-inline:Data-not-available`, and whose `ts` is the current time.
- If the state storage cannot be accessed, `Get` MUST return a datapoint whose `value` is
  `viss-inline:Database-error`, and whose `ts` is the current time. The Apache IoTDB adapter does not comply, see [B.2](#b2-known-deviations-from-the-specified-behavior), D13.
- `Get` MUST NOT fail by other means than these (no exceptions or empty result) and it MUST NOT block for long.
  The server calls it from its single service manager loop, for every client Get, and for every evaluation of a
  subscription, so a slow state storage delays all clients.

**Set.**
`Set` is the server-side entry point of the Set path. In a conforming implementation it does **not** write the
state storage, it delivers the request to the feeder(s) as a `set` message on the server-feeder channel
([section 6.3](#63-server-to-feeder-set)) and returns the timestamp that it put in that message.
An empty result means that the request could not be handled, and the server then responds to the client with
`service_unavailable`.
The reason for this is explained in [section 2.2](#22-design-rationale).
A non-empty result tells that the request has been **accepted for delivery**; it does not tell that a feeder has received it,
nor that the vehicle has acted on it.

### 4.3 Data model

Whatever the database technology is, a datapoint is stored under the key that is the full signal path
([section 3.1](#31-signal-paths)).

| Storage | Location / access | Key | Stored item | Notes |
|---------|-------------------|-----|-------------|-------|
| **Redis** | UDS `/var/tmp/vissv2/redisDB.sock`, database index **1**, no password | the path | the datapoint JSON string, written with `SET`, without expiry | Default. |
| **Memcached** | UDS `/var/tmp/vissv2/memcacheDB.sock` | the path | the datapoint JSON string, without expiration time | |
| **SQLite** | a database file, default `server/vissv2server/serviceMgr/statestorage.db` | row in table `VSS_MAP` where column `path` = the path | columns `c_value`, `c_ts`: the datapoint | The table MUST be pre-provisioned with a row for every signal, see below. |
| **Apache IoTDB** | session to the IoTDB server configured in `iotdb-config.json` | measurement named as the path, below the configured prefix path | the value, with the IoTDB timestamp | Supported by the server only, there is no feeder implementation. |
| **None** | - | - | - | The server returns an implementation defined dummy value on `Get`, `Set` fails. For use without a feeder, e.g. testing. |

**Redis and Memcached.** The stored item is the datapoint JSON string exactly as `Get` returns it.
The writer MUST therefore produce valid JSON, and it MUST use a JSON serializer for the string members, so that characters such as
`"` and `\` in a value are escaped.
`Get` is a single key read, and a write is a single key write, so a reader always sees one complete datapoint.

**SQLite.** The table has the schema
```sql
CREATE TABLE VSS_MAP (path TEXT, c_value TEXT, c_ts TEXT, d_value TEXT, d_ts TEXT)
```
Columns `c_value` and `c_ts` hold the *current* datapoint. A feeder writes with
```sql
UPDATE VSS_MAP SET c_value=?, c_ts=? WHERE path=?
```
and the server reads with `SELECT c_value, c_ts FROM VSS_MAP WHERE path=?`.
Since the feeder only updates, the table MUST contain a row for each signal before the first write; a write to a path
without a row is *not* an error, it just stores nothing, and `Get` then returns `viss-inline:Data-not-available`.
The rows are created by a provisioning tool from the list of signal paths of the tree(s) the server uses
(see [section 8.2](#82-state-storage-deployment)).
The columns `d_value` and `d_ts` (the *desired* datapoint) are not used in a conforming implementation
([B.2](#b2-known-deviations-from-the-specified-behavior), D1).

**Apache IoTDB.** The value is stored with `InsertStringRecord(prefixPath, [`path`], [value], timestamp)`
(the path is quoted with back-quotes since it contains dots), and read with `select last `path` from prefixPath`.
IoTDB keeps the timestamp as a time column, which the server returns as it is read. Connection parameters are
`host`, `port`, `username`, `password`, `queryPrefixPath` and `queryTimeout(ms)`.

### 4.4 Feeder side

A feeder writes datapoints into the state storage. The corresponding operation is not part of the server abstraction,
it is the feeder's own `statestorageSet(path, value, ts)` function, which in the reference feeder
(`feederv4`) implements SQLite, Redis and Memcached.

A feeder:
- MUST write the value and its timestamp together, so that a reader never sees a value with a timestamp that belongs to another value.
- MUST write the datapoint in the data model of [section 4.3](#43-data-model) for the state storage in use.
- MUST write only the signals that are in its scope ([section 5.4](#54-feeder-scope)). Two feeders MUST NOT write the same signal.
- MUST set `ts` to the time of the write or later ([section 3.3](#33-datapoint)). The server uses a change of `ts` to find out that a new
  datapoint was written (curve logging, history), so the feeder SHOULD ensure that two datapoints of one signal do not have the same `ts`.
- MUST NOT send a trigger for a write that failed ([section 6.5](#65-feeder-to-server-subscription-trigger)).

### 4.5 Adding a state storage

To support a new database technology:
1. Select a data model that maps a path to a datapoint ([section 4.3](#43-data-model)), with atomic read and write of a datapoint.
2. Server: implement an adapter with the two operations of [section 4.2](#42-abstraction-in-the-server), where
   `Set` delivers the request to the feeder(s) as the Redis and Memcached adapters do, and add the name to the
   selector of the server's `-s/--statestorage` startup parameter.
3. Feeder: implement the write of [section 4.4](#44-feeder-side), and add the name to the feeder's `-d/--statestorage` parameter.
4. Describe in [section 8.2](#82-state-storage-deployment) how the database is installed, configured and
   provisioned.

The startup parameters:

| Component | Parameter | Values | Default |
|-----------|-----------|--------|---------|
| server (`vissv2server`) | `-s`, `--statestorage` | `sqlite`, `redis`, `memcache`, `apache-iotdb`, `none` | `redis` |
| server | `--dbfile` | SQLite file name | `serviceMgr/statestorage.db` |
| feeder (`feederv4`) | `-d`, `--statestorage` | `sqlite`, `redis`, `memcache` | `redis` |
| feeder | `-f`, `--dbfile` | SQLite file name | `../../server/vissv2server/serviceMgr/statestorage.db` |

---

## 5. Feeder registration interface

### 5.1 Overview

A feeder makes itself known to the server by **registering**. The server in return tells the feeder on which
Unix domain socket file the feeder shall listen, and then connects to it. That connection is the server-feeder channel
of [section 6](#6-server-feeder-channel).
A feeder can **deregister** when it terminates.

The number of feeders that can be registered at the same time is implementation defined.
The reference server is dimensioned for 5 (`MAXFEEDERS`) and rejects further registrations.

### 5.2 Registration socket

At startup, the server creates a UDS listening socket on the file `/var/tmp/vissv2/feederReg.sock`
(removing a file left from a previous run).
A feeder sends **one request** on one connection, reads **one response**, and closes the connection.
The server handles the connections one at a time. The messages are not terminated by line feed
([section 3.5](#35-message-framing)) and MUST NOT be longer than 512 bytes.
The server MUST be started before a feeder registers.

### 5.3 Messages

**Registration request** (feeder to server)
```json
{"action": "reg", "name": "VehicleFeeder"}
```

| Member | Type | Description |
|--------|------|-------------|
| `action` | string | `reg` |
| `name` | string | The name of the feeder. It MUST be unique among the registered feeders. It SHOULD consist of the characters `A-Z a-z 0-9 _ -` only, since the server inserts it in responses and logs as it is. |

**Registration response** (server to feeder)
```json
{"action": "reg", "name": "VehicleFeeder", "sockfile": "/var/tmp/vissv2/feederReg1.sock"}
```

| Member | Type | Description |
|--------|------|-------------|
| `action` | string | `reg` |
| `name` | string | The name from the request. |
| `sockfile` | string | Absolute path of the socket file that the feeder MUST listen on. |

The feeder MUST use the `sockfile` it is given, and MUST NOT assume a file name.
How the server chooses the file name is an implementation matter, see [section 8.1](#81-socket-file-names-and-locations).

**Deregistration request** (feeder to server)
```json
{"action": "dereg", "name": "VehicleFeeder"}
```

**Deregistration response** (server to feeder)
```json
{"action": "dereg", "name": "VehicleFeeder"}
```

Deregistration of a name that is not registered is not an error, the response is the same.
On deregistration the server closes the server-feeder channel of that feeder and releases the name and the resources.

**Error response** (server to feeder)
```json
{"action": "error"}
```

The server MUST respond with the error response if the request
- is not valid JSON (a request longer than 512 bytes is truncated by the reference server, and is then not valid JSON),
- has an `action` other than `reg` or `dereg`, or lacks `action` or `name`, or they are not strings,
- is a registration with a `name` that already is registered.

The server MAY also respond with the error response if the maximum number of feeders is reached.

### 5.4 Feeder scope

A feeder is responsible for the signals in its **scope**, which is a list of path prefixes, e.g. `["Vehicle", "Server"]`
or `["Trailer1"]`. A signal is in the scope if its path is equal to a scope entry, or begins with that entry followed by a
dot (`.`).
The scope is a configuration of the feeder, the reference feeder reads it, and its name, from the file `feederConfig.json`
(startup parameter `-c`):
```json
{"name": "VehicleFeeder", "infoType": "Data", "scope": ["Vehicle", "Server"]}
```
In this version the scope is **not** sent to the server in the registration. The server does not know which feeder is responsible for a signal.
It therefore sends every `set` message to all registered feeders, and it is the feeder that decides whether to act on it
([section 7.1](#71-set)), or to drop it.
A scope can be a whole tree or a branch of a tree. It is not possible to exclude a part of the tree or branch.
The comparison is on whole path segments, so the scope `Vehicle` includes `Vehicle.Speed` but not `VehicleX.Speed`.

### 5.5 Connection

After the registration response has been sent, the server connects to the socket file `sockfile`.
The feeder MUST therefore create the socket, start to listen and be ready to accept a connection as soon as it has received the response.
It MUST first remove an already existing file with that name.
The server waits for a delay before it connects, to give the feeder time (3 seconds in the reference implementation), so the
feeder SHOULD be listening well within that time.
The feeder MUST accept one connection on the socket, which is then used for all following communication.

The server connects once per registration, and the feeder template accepts one connection only (see [B.2](#b2-known-deviations-from-the-specified-behavior), D8).
If the server fails to connect, the registration has no function, and the feeder SHOULD deregister and register again.

Immediately after the connection is established, the server sends the default values `update` messages
([section 6.2](#62-server-to-feeder-default-values)).

---

## 6. Server-feeder channel

### 6.1 General

The server-feeder channel is the persistent UDS connection that the server opens to the socket file
that it gave the feeder at registration ([section 5.5](#55-connection)). It is full duplex and carries messages
in both directions, framed as described in [section 3.5](#35-message-framing) (one JSON object per line).
There is one channel per registered feeder.

Every message has the member `action`, a string that tells the type of the message. The set of messages is:

| `action` | Direction | Section | Purpose |
|----------|-----------|---------|---------|
| `update` | server to feeder | [6.2](#62-server-to-feeder-default-values) | Default values for signals, sent after connect. |
| `set` | server to feeder | [6.3](#63-server-to-feeder-set) | A client Set request, one datapoint per message. |
| `subscribe` | server to feeder | [6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement) | Request to send triggers for a list of paths. |
| `subscribe` | feeder to server | [6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement) | Acknowledgement that the feeder supports triggers. |
| `unsubscribe` | server to feeder | [6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement) | Request to stop sending triggers for a list of paths. |
| `subscription` | feeder to server | [6.5](#65-feeder-to-server-subscription-trigger) | The trigger: a signal has been written to the state storage. |

The same word `subscribe` is used for the request and its acknowledgement; they are told apart by the direction and by
the member `status` that only the acknowledgement has.
The word *subscription* in `subscription` refers to the VISS subscription that the trigger serves,
and `subscribe`/`unsubscribe` refer to the *notification list* of the feeder, see below. They do not map one to one to the subscribe and unsubscribe requests of the client.

A receiver that gets an unknown `action`, MUST discard the message ([section 3.5](#35-message-framing)).
The action `invoke` is reserved for a later version ([section 9](#9-versioning-and-extensibility)), and MUST NOT be used for other purposes.

### 6.2 Server to feeder: default values

```json
{"action": "update", "defaultList": [{"path": "Vehicle.Cabin.Door.Row1.DriverSide.IsLocked", "default": "false"}, {"path": "Vehicle.Powertrain.Type", "default": "COMBUSTION"}]}
```

| Member | Type | Description |
|--------|------|-------------|
| `defaultList` | array of objects | Signals with a default value. |
| `defaultList[].path` | string | Full path of a signal. |
| `defaultList[].default` | string | The default value, in the VSS domain representation ([section 3.4](#34-values)). |

**Purpose.** The trees that the server manages can define a default value for a signal. The server sends them to the feeders when a
feeder connects, so that the state storage is initialized with a value for signals that the vehicle may never
report, or has not yet reported. Without it a Get request returns `viss-inline:Data-not-available` for such a signal.

**Source and delivery.** The server reads the default values from the files `defaultList1.json`, `defaultList2.json`, ... in its working
directory. The files are created at server startup (when it is started with the startup parameter `-d`/`--dpop`),
one for each tree that has defaults. When the server has connected to a feeder ([section 5.5](#55-connection)) it sends
that feeder one `update` message per file, in the order of the numbers.
Since the server does not know the scope of the feeders, **every** feeder receives the defaults of **all** trees,
also of signals that are not in its scope.
If no file exists the server sends no `update`.

**Feeder behaviour.** For each element of `defaultList` whose `path` is in the feeder's scope the feeder SHOULD write a datapoint
with `value` set to `default` and `ts` set to the current time, to the state storage ([section 4.4](#44-feeder-side)).
It MUST NOT write the defaults of signals that are outside its scope, since they belong to another feeder.
A feeder that has just connected has an empty notification list, so no trigger is sent for these writes
([section 6.5](#65-feeder-to-server-subscription-trigger)).
An element with a missing or empty `path` MUST be skipped, other elements of the list MUST still be processed.
There is no response.

### 6.3 Server to feeder: Set

```json
{"action": "set", "data": {"path": "Vehicle.Cabin.Door.Row1.DriverSide.IsLocked", "dp": {"value": "true", "ts": "2026-12-14T10:18:34.749Z"}}}
```

| Member | Type | Description |
|--------|------|-------------|
| `data.path` | string | Full path of the signal to set ([section 3.1](#31-signal-paths)). |
| `data.dp.value` | string | The value that the client wants. A string in the VSS domain representation ([section 3.4](#34-values)), with all JSON special characters escaped. |
| `data.dp.ts` | string | The time when the server accepted the request ([section 3.3](#33-datapoint)). |

The server sends this message to **all** feeders ([section 7.1](#71-set)), after it has validated the request:
the signal exists, it is writable, the value is valid for the datatype of the signal and the client is authorized.
A feeder can therefore rely on that the server has done this, but it MUST still check that the signal is in its scope.

A client Set request with several signals (VISS *Multiple Data Update*) results in **one `set` message per signal**, sent in the order
of the request. The messages are independent of each other, the API provides neither atomicity nor a group identifier.
A feeder cannot tell that messages belong together other than by their timestamps being close.

There is no response from the feeder. See [section 7.1](#71-set) for the consequences.

### 6.4 Server to feeder: trigger requests and acknowledgement

The server asks a feeder to send triggers for a list of paths, and to stop sending them, with:

```json
{"action": "subscribe", "path": ["Vehicle.Speed", "Vehicle.CurrentLocation.Latitude"]}
```
```json
{"action": "unsubscribe", "path": ["Vehicle.Speed"]}
```

| Member | Type | Description |
|--------|------|-------------|
| `path` | array of strings | One or more full signal paths. MUST NOT be empty. |

These messages maintain the **notification list** of the feeder: `subscribe` adds the paths to the list, `unsubscribe` removes them.
The notification list is a set, adding a path that already is on the list has no effect, and removing one that is not on it has no effect.
The feeder MUST send a trigger ([section 6.5](#65-feeder-to-server-subscription-trigger)) for a path on its notification list each time
it writes the signal to the state storage.

The server sends `subscribe` when a client subscription that uses a `range`, `change` or `curvelog` filter is created
(`timebased` subscriptions do not need triggers), for the paths that no earlier subscription has asked triggers for.
It sends `unsubscribe` when a client unsubscribes, for the paths that no remaining subscription uses.
This includes subscriptions that end without a client unsubscribe request, i.e. when the client connection is closed or when a token or consent is cancelled.
The server MUST NOT send the messages with an empty list.
It sends them to **all** feeders, including those that are not responsible for the paths.

A feeder that supports triggers MUST respond to **each** `subscribe` message with the acknowledgement
```json
{"action": "subscribe", "status": "ok"}
```

| Member | Type | Description |
|--------|------|-------------|
| `status` | string | `ok` if the feeder has added the paths to its notification list and supports triggers. Any other value means that it does not. |

The acknowledgement tells the server that it can rely on triggers and need not poll ([section 7.3](#73-subscription-triggers)).
It does not name the paths, it is a statement of the capability of the feeder.
There is no response to `unsubscribe`.
A feeder that does not support triggers MAY ignore both messages, or respond to `subscribe` with a `status` that is not `ok`.
A feeder MUST ignore members of `subscribe` and `unsubscribe` other than `action` and `path`:
a later version of this specification may add members.

### 6.5 Feeder to server: subscription trigger

```json
{"action": "subscription", "path": "Vehicle.Speed"}
```

| Member | Type | Description |
|--------|------|-------------|
| `path` | string | Full path of the signal that was written to the state storage. |

The trigger has **no value or timestamp**. It only tells the server that the datapoint in the state storage for that
path was updated, and the server reads the datapoint from the state storage ([section 7.3](#73-subscription-triggers)).
The state storage is thereby the only carrier of data in the read direction, which keeps the two paths consistent.

The feeder MUST send a trigger only after the write of the datapoint to the state storage has **successfully completed**,
and the datapoint therefore can be read, and only for paths on its notification list.
It MUST send one trigger for each write, also if the value is the same as the previous one: the server decides, by its filter, whether a change is of
interest, and a feeder that suppresses triggers can prevent a `change` or `curvelog` subscription from working properly.
The server ignores a trigger for a path that no subscription currently uses.

There is no response.

---

## 7. Behavioral requirements

### 7.1 Set

1. A client Set request is validated by the server on the northbound side. Only if it is valid is anything sent southbound.
2. The server sends one `set` message ([section 6.3](#63-server-to-feeder-set)) per signal to every connected feeder.
   It does **not** write the value to the state storage.
3. The server responds to the client when the message has been queued for delivery to the feeders (the timestamp in the response is the `ts` of the message). It does not wait for the feeder or for the vehicle.
   The client response is therefore *accepted*, not *performed*. It is also given when no feeder is connected, since
   the server cannot know whether there is a feeder that is responsible for the signal.
   The response is an error (`service_unavailable`) only if the request could not be handled, see [section 4.2](#42-abstraction-in-the-server).
4. A feeder that receives a `set` message MUST
   1. discard it, without any error response, if `data.path` is not in the feeder's scope,
   2. otherwise convert it to the format of the vehicle domain, and send it on to the vehicle interface ([section 8.5](#85-data-conversion)).
5. The feeder SHOULD NOT write the requested value to the state storage because it has been requested.
   The state storage is to hold the value that the vehicle has reported ([section 2.2](#22-design-rationale)),
   so clients read the new value when the vehicle has changed it, and the feeder then has written it by the procedure of [section 7.2](#72-state-update).
6. Messages are delivered over a stream, so they arrive in the order that the server sent them. A feeder MUST process the `set` messages in that order, for
   one signal at least.
7. In this version the feeder has no means to tell the server that it could not, or did not want to, perform a Set. A client sees the failure
   as that the value in the state storage does not change.

### 7.2 State update

1. When the feeder receives data from the vehicle for a signal in its scope, it converts it to the VSS domain
   ([section 8.5](#85-data-conversion)), and writes the datapoint to the state storage ([section 4.4](#44-feeder-side)).
2. If the write succeeds, and the path is on the feeder's notification list, the feeder sends a trigger
   ([section 6.5](#65-feeder-to-server-subscription-trigger)). Writing comes first and the trigger after,
   never the opposite, as the server reads the state storage on reception of the trigger.
3. If the conversion fails the feeder SHOULD write the datapoint with the value `viss-inline:Data-conversion-failed` ([section 3.4.1](#341-in-line-error-values)),
   and send the trigger, instead of dropping the data. A failure is then visible to the client, and does not look like an unchanged value.
4. If the write fails the feeder MUST NOT send a trigger.
5. The write frequency is a feeder choice. It SHOULD NOT be higher than needed, since every write is a trigger and a state storage
   operation, and it SHOULD be at least as high as the highest rate that a client reasonably can expect for the signal.

### 7.3 Subscription triggers

This section describes how the server uses the trigger primitives. The behaviors are for the server and the feeder together.

**Handshake.** When a subscription with a `range`, `change` or `curvelog` filter is created:
1. The server sends `subscribe` with the new paths to the feeders ([section 6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement)).
2. A feeder that supports triggers adds the paths to its notification list and responds `{"action": "subscribe", "status": "ok"}`.
3. When the server receives the acknowledgement, it records that the feeder supports triggers, and stops polling the state storage for these subscriptions
   ([section 7.4](#74-subscription-evaluation-and-polling-fallback)).
4. From then on, each time the feeder writes one of the paths to the state storage, it sends a trigger.
5. On reception of the trigger the server reads the datapoint from the state storage (operation `Get`)
   and evaluates the filter of the subscriptions that use the path:
   - `range`: the value is within the range,
   - `change`: the value differs from the one in the last notification, according to the filter parameters,
   - `curvelog`: the datapoint is a new sample for the curve logging algorithm.

   If the filter is satisfied, the server sends a notification to the client.
   A subscription may have several paths. A trigger for a path is evaluated for that path, and the filter's baseline (the value of the previous evaluation, used by `change`) is kept per path. If any path satisfies the filter the notification contains the datapoints of all the paths of the subscription.
6. When the last subscription that uses the paths is unsubscribed, the server sends `unsubscribe` to the feeders.

```
Client            Server                      Feeder              State storage
  | subscribe       |                            |                      |
  |---------------->| {"action":"subscribe",     |                      |
  |                 |   "path":["Vehicle.Speed"]}|                      |
  |                 |--------------------------->| add to notif. list   |
  |                 |  {"action":"subscribe",    |                      |
  |                 |   "status":"ok"}           |                      |
  |                 |<---------------------------|                      |
  |  subscription   |                            |   vehicle data       |
  |  response       |                            |   arrives            |
  |<----------------|                            |--------------------->| write Vehicle.Speed
  |                 |  {"action":"subscription", |                      |
  |                 |   "path":"Vehicle.Speed"}  |                      |
  |                 |<---------------------------|                      |
  |                 | Get(Vehicle.Speed)         |                      |
  |                 |------------------------------------------------->|
  |                 |<-------------------------------------------------|
  |  notification   | evaluate filter            |                      |
  |<----------------|                            |                      |
```

**Why this matters most for slow signals.** With triggers, the time from a new value being written until the client
has been notified is the time for a UDS message and a state storage read, independent of how seldom the signal changes.
Without triggers the server must poll at an interval that is shorter than the shortest time resolution wanted by the
client, for the whole life of the subscription ([section 7.4](#74-subscription-evaluation-and-polling-fallback)).

**Trigger support is all or nothing.** The acknowledgement is not tied to a path or a feeder.
When the server has received it, it relies on triggers for all signals and all feeders.
A feeder that acknowledges MUST send triggers for all paths on its notification list. In a system with several feeders either all of them
SHOULD support triggers or none of them, see [section 8.6](#86-multiple-feeders).

### 7.4 Subscription evaluation and polling fallback

For subscriptions with `range`, `change` or `curvelog` filters, the server does not know about changes of the state storage unless it is told.
Until it has received an acknowledgement ([section 6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement)) from a feeder, the server
therefore **polls**: it reads the signal from the state storage periodically and evaluates the filters on the result.
The polling interval is a server implementation matter, and it may differ between filter types.
For this to work the signal must be written more often than the server polls, otherwise values are lost.

**Probing for trigger support.** The server does not know in advance whether a feeder supports triggers.
It finds out by sending `subscribe` messages, and if it receives no acknowledgement it concludes that triggers are not supported.
The intent is that a server that has sent a small number of `subscribe` messages (5 in the reference server) without getting any acknowledgement stops sending them,
and keeps polling. A server MUST NOT stop sending `subscribe` messages, or fall back to polling, as long as feeders acknowledge them.
The reference server counts only `subscribe` messages that are not acknowledged, and an acknowledgement resets the count.

Consequences of the polling scheme, for the server and the state storage:
- A signal that changes seldom is read many times without any news.
- The latency of a notification is up to one polling interval.
- A state storage that is slow to read limits the achievable polling rate for all subscriptions together.

`timebased` subscriptions, and `history` requests, are not affected, as they are driven by timers in the server.
Curve logging buffers samples in the server and uses a change of the timestamp in the datapoint to tell that a sample is new,
so `ts` MUST differ between two datapoints that are different samples ([section 4.4](#44-feeder-side)).

### 7.5 Lifecycle

**Startup order.** The state storage, then the server, then the feeder(s). The server needs the state storage, and the
feeder needs the registration socket and the state storage. A feeder that is started before the server SHOULD
retry the registration ([section 8.3](#83-feeder-robustness)).

**Registration and connect.** The server then connects to the feeder after a delay ([section 5.5](#55-connection)),
then it sends the `update` messages if there are any ([section 6.2](#62-server-to-feeder-default-values)).
After that the feeder sends and receives all messages on the channel.
A feeder that connects after clients have created subscriptions does **not** receive `subscribe` messages for them.
In this version the server only sends `subscribe` for the new paths of each subscription. See [B.2](#b2-known-deviations-from-the-specified-behavior), D5.

**Deregistration.** A feeder deregisters ([section 5.3](#53-messages)). The server closes the channel and forgets the feeder.
The data that the feeder has written to the state storage stays there, with its old timestamp.
The server does not remove it. Clients then read values that become older and older.

**Termination of the connection.** If the feeder closes the channel, or the server does, the other side gets an end-of-stream.
The server logs it and goes on, and `set` messages to that feeder are lost. A feeder that finds that the channel is closed by the server SHOULD
register again ([section 8.3](#83-feeder-robustness)).

---

## 8. Guidelines (informative)

This chapter contains recommendations and descriptions of how the reference implementation realizes the interface,
where the API allows several solutions. A different solution that meets the normative requirements of the
previous chapters is equally conforming.

### 8.1 Socket file names and locations

The API only requires that the server tells the feeder, in the registration response, the socket file that the feeder
shall listen on ([section 5.3](#53-messages)). It does not say how the server comes up with the file name, nor how the
two sides agree on the directory. That the name is passed in the registration response is one of several
possible solutions. The ones that are known:

| Solution | Description | Used by |
|----------|-------------|---------|
| **Name assigned by the server at registration** | The server derives a name when it receives the registration request and returns it. The feeder needs to know the registration socket only. A feeder can be added without any configuration change in the server. | feederv4, and the server of this repository. |
| **Name agreed in advance** | The name is fixed on both sides before start, e.g. configured in the server in the file `uds-registration.json` (member `serverFeeder`) and set in the feeder code or by a startup parameter. No registration is needed, but a feeder cannot be added without a change of configuration, and there can be only one feeder per file name. | feederv2, feederv3, feeder-evic and feeder-rl (older interface versions, [B.3](#b3-history-of-the-feeder-interface)). |
| **Name derived from the feeder name** | The socket file is `<directory>/<feeder name>.sock`. The names are stable over restarts of the server, which helps in a system where the feeder is started before the server. | Not used by the reference implementation. |

The socket paths of the state storages are looked up in `uds-registration.json` in the working directory of the server, by tree root name. The value used by the reference implementation, by the server and by its helper tools, is the wildcard root name `*`, which matches any tree, so a single entry with the root `*` holds the socket paths for all trees. Both registration files in this repository, `uds-registration.json` and `uds-registration.docker.json`, use it.
The reference server assigns names of the form `/var/tmp/vissv2/feederReg<N>.sock`, where `N` is a counter that
starts at 1 when the server starts and is incremented for every registration request it decodes, whether it succeeds or not.
The name of the socket file of a feeder is thus not stable between runs, and a feeder MUST NOT save it.

Other recommendations:
- Keep all the socket files of the stack in one directory, with access only for the users that run the server, the feeders and the state storage.
  Create the directory at installation, not at runtime: `/var/tmp/vissv2/` on Linux. On a system where `/var/tmp` is not writable, or in a container, the
  directory is a deployment parameter, e.g. `/tmp/docker/` in the Docker setup of this repository.
- The registration socket, and the socket files of the feeders, allow anyone who can connect to them to act as a feeder or a server, so
  restrict them to the owner and group (e.g. mode `0660`), and run the components as the same user, or group.
  The feeder MUST remove an old socket file with the same name before it listens ([section 5.5](#55-connection)).
- A path of a UDS file is limited in length by the operating system (about 100 characters), keep directory and file names short.

### 8.2 State storage deployment

**Redis.** The reference server uses the configuration file `redis/redisNative.conf` and starts the daemon at startup (`redisNativeInit.sh`)
if it does not respond. The relevant settings are
```
port 0                                    # no TCP, UDS only
unixsocket /var/tmp/vissv2/redisDB.sock
unixsocketperm 777                        # tighten this in a product
```
and clients select database index **1** (the index is not configurable in this version).
Whether the data survives a restart of the daemon depends on the Redis persistence configuration. Plan for that the state storage is empty after a restart until the feeders have written the signals.
The Redis state storage also needs a datapoint for the VIN, `Vehicle.VehicleIdentification.VIN`, if the MQTT transport protocol is used,
which is provisioned by the helper `server/vissv2server/serviceMgr/redisVinFeeder`.

**Memcached.** Started by `memcacheNativeInit.sh`: `memcached -d --unix-mask=755 --unix-socket=/var/tmp/vissv2/memcacheDB.sock`.
Memcached is a cache. It may evict items when it runs out of memory, which a `Get` then reports as `viss-inline:Data-not-available`;
dimension it for the number of signals.

**SQLite.** The database file must exist and contain the table `VSS_MAP` with a row for every signal ([section 4.3](#43-data-model)).
It can be generated from the list of leaf signals of the tree(s), which the server can write at startup (startup parameter `-p/--pathlist`),
for example by the SQLite state storage manager in [COVESA ccs-components](https://github.com/COVESA/ccs-components/tree/master/statestorage/sqlImpl).
Two processes (the server and the feeder) access the same file, so keep transactions short and put the file on a local file system.
The server and the feeder must be given the same file name (`--dbfile` and `-f/--dbfile`).
SQLite stores the data in a file, so it survives a restart of the system.

**Apache IoTDB.** Configured by `iotdb-config.json` in the working directory of the server. The VISSR feeder template has no IoTDB support,
so a feeder for IoTDB has to implement the write operation of [section 4.4](#44-feeder-side) itself.

**Choice.** The state storage is accessed on every client Get, and on every evaluation of a subscription filter, from a single thread
of the server. Select one that has a low read latency, and that is local to the node of the server.

### 8.3 Feeder robustness

- **Startup.** Be prepared that the server is not yet running. Retry the registration with a delay (e.g. once per second) until it succeeds.
  Connect to the state storage independently of the registration, it is needed for writing datapoints but not for registering.
- **Listen at once.** The socket file name is not known until the registration response has been received, so the feeder cannot listen earlier.
  Create the listener as the first thing after the response, before any other initialization, since the server connects after a short delay ([section 5.5](#55-connection)).
- **Single reader and writer.** The channel is a stream. Use one reader and one writer for it, and one queue between the writer and the other threads of the feeder, so that
  messages do not get interleaved. Make the queue non-blocking or bounded with a drop and log, so that a slow server cannot stall the feeder's handling
  of vehicle data.
- **Malformed input.** Never terminate because of a malformed message from the server. Check the type of every member before use.
- **Lost connection.** If the channel is closed by the server, deregister (best effort) and register again.
- **Clean exit.** Send the deregistration request before terminating, and remove the socket file.
- **Clock.** The timestamp of a datapoint is the time of the write. Use a clock that does not jump backwards (or at least not between two writes of one signal).

### 8.4 Feeder structure

The feeder template has two interface clients, each in its own thread: one towards the server and the state storage, the other towards
the vehicle interface. Between them is a *map and scale* function, which converts names and values between the domains.
The vehicle interface client is the only part that is vehicle specific, and it is the part that a developer of a feeder for a new vehicle interface
replaces. The server side client is the realization of this document, and can be reused as it is.

```
  server <== UDS channel ==> +-----------------------------+
                             | server / state storage      | ==> state storage
                             | client (this specification) |
                             +-----------------------------+
                                           ^
                                           v
                             +-----------------------------+
                             |        map and scale        |
                             +-----------------------------+
                                           ^
                                           v
                             +-----------------------------+
                             | vehicle interface client    | <==> vehicle
                             | (vehicle specific)          |
                             +-----------------------------+
```

See `feeder/feeder-template/README.md` and the README of the respective feeder.
The map and scale function is realized in the template, so the vehicle client does not do any conversion.
A developer who uses the template implements the vehicle client only, which is described in [section 8.4.1](#841-vehicle-client-interface-implementation).

#### 8.4.1 Vehicle client interface implementation

*This section is normative for those who use the feeder template and implement a vehicle client for it.*
Everything that the template already does, which is the rest of this document, is then informative.
A vehicle client is correct if it follows the requirements of [8.4.1.3](#8413-requirements-on-the-vehicle-client),
whatever the vehicle interface is.

##### 8.4.1.1 What the template provides

The feeder template (`feeder/feeder-template/feederv4`) realizes the following, so a vehicle client does not have to:

| Provided by the template | Described in |
|--------------------------|--------------|
| Registration with the server, listening for and accepting the server's connection, and the framing of the messages on the channel | [5](#5-feeder-registration-interface), [6](#6-server-feeder-channel), [3.5](#35-message-framing) |
| Scope check of `set` messages, so that the vehicle client only gets the ones that are for its feeder | [5.4](#54-feeder-scope), [7.1](#71-set) |
| Writing datapoints to the state storage, with the timestamp, and the choice of state storage | [4.4](#44-feeder-side) |
| The notification list, and the triggers to the server | [6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement), [6.5](#65-feeder-to-server-subscription-trigger) |
| Writing of default values | [6.2](#62-server-to-feeder-default-values) |
| Conversion of names and values between the vehicle and the VSS domains | [8.5](#85-data-conversion) |

##### 8.4.1.2 The interface

The vehicle client is a function that the template starts as a goroutine, and which the template connects to the rest of the feeder with two Go channels.
Its signature is the following, where `FeederMap` is the type of an entry of the map file, which the vehicle client may ignore:

```go
func initVehicleInterfaceMgr(fMap []FeederMap, inputChan chan DomainData, outputChan chan DomainData)
```

The unit of data on both channels is
```go
type DomainData struct {
    Name  string // the name of the signal
    Value string // the value of the signal, always a string
}
```

| Channel | Direction | The vehicle client | `Name` is | `Value` is | Capacity |
|---------|-----------|--------------------|-----------|------------|----------|
| `inputChan` | vehicle to feeder | **sends** on it | the name of the signal in the **vehicle domain** | the value in the vehicle domain, in the vehicle domain's units | 3 |
| `outputChan` | feeder to vehicle | **receives** from it | the name of the signal in the **vehicle domain** | the value in the vehicle domain, in the vehicle domain's units | 3 |

The names are the ones of the *vehicle domain* in both directions, the template converts to and from the VSS names and values.
Note that the channel names are those of the feeder: *input* is what comes into the feeder from the vehicle.
There is no timestamp, the feeder sets it when it writes to the state storage ([section 3.3](#33-datapoint)).
There is no error channel.

What the template does with the data between the channels and the server side:

| Direction | Data | Result |
|-----------|------|--------|
| vehicle to VSS | a name that is in the map file | `Name` becomes the VSS path, and `Value` is converted to the VSS representation. The datapoint is written to the state storage, and a trigger is sent if the path is on the notification list. |
| vehicle to VSS | a name that is in the map file, but a value that cannot be converted | The datapoint is written with the value `viss-inline:Data-conversion-failed`, see [3.4.1](#341-in-line-error-values). |
| vehicle to VSS | a name that is **not** in the map file | The datapoint is written under that name, with the value `viss-inline:Data-conversion-failed`. See [B.2](#b2-known-deviations-from-the-specified-behavior), D20. |
| vehicle to VSS | an empty `Name` | Ignored. |
| VSS to vehicle | a `set` message for a signal in the scope of the feeder, and in the map file | The vehicle client gets `Name` as the vehicle domain name, and the converted `Value`. |
| VSS to vehicle | a signal in the scope, but a value that cannot be converted, or a signal that is not in the map file | The vehicle client gets a `Value` that begins with `viss-inline:`. `Name` is the vehicle name or, for a signal that is not in the map file, the VSS path. |
| both | no map file, or one without entries | No conversion: names and values are passed on as they are. |

The map file has an entry for each signal in *both* directions, with the VSS path and with the vehicle name, so a name that is given in the wrong domain is converted the wrong way.

##### 8.4.1.3 Requirements on the vehicle client

**Receiving data from the feeder (`outputChan`)**

1. The vehicle client MUST read `outputChan` for as long as the feeder runs, also when it has nothing to send.
   The feeder handles both directions in one loop. If nothing reads `outputChan`, the loop stops after a few messages and then the
   feeder neither gets data from the vehicle nor handles any more Set requests.
2. The vehicle client MUST discard a message from `outputChan` that has an empty `Name`, or a `Value` that begins with `viss-inline:`
   ([section 3.4.1](#341-in-line-error-values)). It is a request that could not be converted, and it MUST NOT be sent to the vehicle.
3. The vehicle client SHOULD NOT assume that the Set is performed when it has been sent to the vehicle: the vehicle may refuse it, or perform it later.
   The state storage is updated when the vehicle reports the value, see requirement 9.
4. The vehicle client SHOULD send the messages to the vehicle in the order it received them. The template delivers them in the order that the
   server sent them ([section 7.1](#71-set)). A *Multiple Data Update* arrives as one message per signal, and the vehicle client cannot tell that they belong together.

**Sending data to the feeder (`inputChan`)**

5. The vehicle client MUST send on `inputChan` and receive from `outputChan` in different goroutines, or else send without blocking
   (a `select` with a `default`) and then drop what does not fit. The feeder's loop blocks when it sends to the vehicle client while the client is blocked on a send to the
   feeder. A vehicle client that has a single goroutine with a blocking send stops the feeder in this way.
6. The vehicle client MUST send the name of the signal as it is written in the *vehicle domain column* of the map file. It SHOULD NOT send a name
   that is not in the map file, since the template then writes it to the state storage as it is (D20). A vehicle signal that has no VSS signal is simply not sent.
7. The vehicle client MUST send the value as a string, in the vehicle domain's representation that the scaling file expects:
   a decimal number for a signal with a linear conversion, the vehicle's enumeration value for a signal with an enumeration conversion.
   A signal that has no conversion in the scaling file is passed on unchanged, so its value must already be in the VSS representation ([section 3.4](#34-values)),
   for example `true` or `false` for a boolean.
8. The vehicle client MUST send a value when the vehicle reports it, and it SHOULD send the current value of each signal at startup, so that a Get request does not get
   `viss-inline:Data-not-available`. It SHOULD NOT send the same value again and again at a high rate, since every value results in a state storage write and, for a signal that
   is on the notification list, a trigger ([section 7.2](#72-state-update)).
9. The vehicle client MUST send the value that the vehicle reports *after* it has acted on a Set request. That is how the state storage, and thus the clients, learn the result ([section 7.1](#71-set)).
10. The vehicle client MUST NOT close either channel.
    Until the server has connected to the feeder (a few seconds after registration, [section 5.5](#55-connection)) the feeder
    cannot write to the state storage, and it takes only a few messages from `inputChan` before it stops reading it. A vehicle client that sends
    in this period, as it does if the vehicle reports constantly, is therefore held up by a blocking send (which is fine, in a goroutine of its own, requirement 5)
    and loses what it sends with a non-blocking send, which is also fine, since the current values are sent again.

A vehicle signal that becomes unavailable is not reported, as there is no error channel in this version. The last value then stays in the state storage with its old timestamp ([section 7.5](#75-lifecycle)).

##### 8.4.1.4 How to add a vehicle client to the template

1. Copy the directory `feeder/feeder-template/feederv4` to a directory of your own.
2. Replace the function `initVehicleInterfaceMgr` in `feederv4.go`, which is a simulator, by one that has the same signature, and the behavior that is described above.
   The rest of the template, including `main`, is then used as it is. The simulator's helper functions may be removed or left, they are not called any more.
3. Create the map and scaling files with the [Domain Conversion Tool](../tools/DomainConversionTool) and give them to the feeder with `-m` and `-s`.
   If the vehicle client already delivers VSS names and values, run the feeder without map file, and no conversion is done.
4. Give the feeder a name and a scope in `feederConfig.json` (`-c`, [section 5.4](#54-feeder-scope)), and give it the same state storage as the server (`-d`, `-f`, [section 4.5](#45-adding-a-state-storage)).
   Leave `-i` at its default value `internal`, the other value is for a simulation that uses a file with VSS data.
5. Start the state storage, then the server, and then the feeder. The template registers once, so the server must be running ([section 7.5](#75-lifecycle), and D19 in [B.2](#b2-known-deviations-from-the-specified-behavior)).

A skeleton of a vehicle client follows. The functions `openVehicleBus` and the methods of `vehicleBus` are the vehicle specific parts that are to be written, the rest realizes the requirements above.

```go
package main

import (
	"errors"
	"os"
	"strings"

	"github.com/covesa/vissr/utils"
)

// vehicleBus is the vehicle specific part, e.g. a CAN or a FlexRay interface.
type vehicleBus interface {
	// Read blocks until the vehicle reports a signal, and returns its vehicle domain name and value.
	Read() (name string, value string, err error)
	// Write requests the vehicle to set the signal to the value.
	Write(name string, value string) error
}

// openVehicleBus connects to the vehicle interface. To be written.
func openVehicleBus() (vehicleBus, error) {
	return nil, errors.New("openVehicleBus is not implemented")
}

func initVehicleInterfaceMgr(fMap []FeederMap, inputChan chan DomainData, outputChan chan DomainData) {
	bus, err := openVehicleBus()
	if err != nil {
		utils.Error.Printf("initVehicleInterfaceMgr: cannot open the vehicle interface, err = %s", err)
		os.Exit(1)
	}
	go func() { // vehicle to feeder: a goroutine of its own, so that outputChan is always read
		for {
			name, value, err := bus.Read()
			if err != nil {
				utils.Error.Printf("initVehicleInterfaceMgr: read from the vehicle failed, err = %s", err)
				return // or reconnect
			}
			inputChan <- DomainData{Name: name, Value: value}
		}
	}()
	for out := range outputChan { // feeder to vehicle
		if len(out.Name) == 0 || strings.HasPrefix(out.Value, utils.InlineErrorPrefix) {
			continue // a Set request that could not be converted, it must not reach the vehicle
		}
		if err := bus.Write(out.Name, out.Value); err != nil {
			utils.Error.Printf("initVehicleInterfaceMgr: write to the vehicle failed, err = %s", err)
		}
	}
}
```

Requirement 5 is met by the reader being a goroutine of its own, and requirement 2 by the check in the loop.
A vehicle interface where a write may take a long time should do the writes in a goroutine of their own as well,
with a queue, so that `outputChan` is read at a steady pace.

##### 8.4.1.5 Testing a vehicle client

- Test it without the server by calling `initVehicleInterfaceMgr` in a test with two channels of capacity 3, and a fake `vehicleBus`.
  Check that it drops `viss-inline:` messages, that it still reads `outputChan` while it is blocked sending on `inputChan` (let nothing read the other side), and that it passes signals both ways.
- Test the conversion with `convertDomainData` and the real map and scaling files, which is the same code that the feeder runs.
- Test the whole stack with the server, and a client that does a Get, a Subscribe with a `change` filter, and a Set ([section 8.7](#87-testing-a-feeder)).

### 8.5 Data conversion

Conversion between the vehicle domain and VSS is the responsibility of the feeder, and is not visible in the southbound API:
the server, and the state storage, only see VSS signals and values. The reference feeder uses two files, generated by the
[Domain Conversion Tool](../tools/DomainConversionTool): a map file (`.cvt`) with the pairs of vehicle signal name and VSS path, and
a scaling file (`.json`) with the conversion for the pair, which is either
- an enumeration: `{"VSS-VALUE": "vehicle-value", ...}`, or
- a linear function: `[A, B]` that gives `vss = A * vehicle + B`.

The conversion is applied in both directions: *vehicle to VSS* before a datapoint is written to the state storage, and
*VSS to vehicle* on a `set` message. A value that cannot be converted (not in the enumeration, not a number, a zero `A` in the inverse of a linear function)
is reported with the in-line error `viss-inline:Data-conversion-failed` ([section 7.2](#72-state-update)).

### 8.6 Multiple feeders

- Give each feeder a different scope, and make sure that no signal belongs to two scopes ([section 4.4](#44-feeder-side)). Typical cases are
  one feeder per tree, e.g. `Vehicle` and `Trailer1`, or one feeder per vehicle network.
- All feeders receive all `set` messages, and all `subscribe` requests and defaults, and have to ignore what they are not responsible for
  ([section 5.4](#54-feeder-scope)). The cost is a scope check for each message. Keep the scope as a sorted list, or a trie, if it is large.
- Triggers are all or nothing ([section 7.3](#73-subscription-triggers)). If feeders in a system differ in this, the signals of the one that does not support triggers
  get a delayed notification, or none, depending on how the server is built, since the first acknowledgement ends the polling for all subscriptions.
  Make all feeders support triggers, or none.
- The server connects to the feeders one at a time, and waits between them. Start the feeders in sequence, not at the same instant.

### 8.7 Testing a feeder

- A feeder can be tested against the server without a vehicle by using the feeder's built in simulator, and a client.
  `runstack.sh` in the repository root starts the server and one or two feederv4 instances.
- To test the server-feeder channel in isolation, use `socat` or `nc -U`: listen on a socket file, send a registration request to the
  registration socket, and send and observe messages on the channel. Remember the line feed at the end of every message.
- Check the state storage with the database's own client, e.g. `redis-cli -s /var/tmp/vissv2/redisDB.sock -n 1 GET Vehicle.Speed`.

---

## 9. Versioning and extensibility

### 9.1 Version numbers

The specification uses [semantic versioning](https://semver.org/) `MAJOR.MINOR.PATCH`.
- A **PATCH** change clarifies the text, or corrects an error, without changing what a conforming component does.
- A **MINOR** change adds features in a way that is backward compatible: a component that implements version `X.Y` interoperates with one
  that implements `X.Z`, for the features that both have.
- A **MAJOR** change is not backward compatible.

This document is version **1.1.0**. Versions 1.0.0 and 1.1.0 have no version negotiation, a component cannot find out the version of the other.
Version 1.1.0 adds [section 8.4.1](#841-vehicle-client-interface-implementation) and the text that refers to it. The messages and the data model of 1.0.1 are unchanged.

### 9.2 Rules for extension

To make future minor versions backward compatible, a component that implements 1.0.0 or later MUST follow these rules, which are also part of this version:
1. A receiver MUST ignore members of a message that it does not know ([section 3.5](#35-message-framing)).
2. A receiver MUST discard a message with an `action` that it does not know, and MUST continue with the next message.
3. A new action, or a new member that changes behavior, introduced in a later version MUST be optional and be accompanied by a way for the peers to tell that they support it, so that a peer that implements 1.0.0 continues to work.
4. The members `action` and `name` of the registration request and response, and the members `action` and `path` of the channel messages, keep their meaning.
5. The framing ([section 3.5](#35-message-framing)) and the data model of a datapoint ([section 3.3](#33-datapoint)) change only in a new major version.

### 9.3 Reserved

The following are reserved for later versions, and MUST NOT be used for any other purpose in version 1.x:
- the action `invoke` on the server-feeder channel, and the information type `Service`, for vehicle services,
- the member `infoType` and the member `scope` of the registration request,
- the prefix `viss-inline:` of values ([section 3.4.1](#341-in-line-error-values)).

The reference feeder reads `infoType` (the only value is `Data`) and `scope` from its own configuration file, but does not send them in the registration request.

### 9.4 Candidate extensions

The following are known gaps that are candidates for a later version. They are not part of this version, and the list is not a plan.
- Sending the scope, and the information type, in the registration request, so that the server can route `set` and `subscribe` messages
  only to the feeders concerned.
- A response from the feeder to a `set` message, so that a failure can be reported to the client.
- A grouping identifier on the `set` messages of a multiple data update.
- Exclusion of parts of a tree from a scope.
- Version information in the registration, and a capability exchange.
- A trigger acknowledgement per feeder or per path.
- Invocation of vehicle services (`invoke`).

---

## Annex A: Message summary (normative)

### A.1 Registration interface (socket `/var/tmp/vissv2/feederReg.sock`)

| Message | Direction | JSON |
|---------|-----------|------|
| Registration request | feeder to server | `{"action": "reg", "name": "<name>"}` |
| Registration response | server to feeder | `{"action": "reg", "name": "<name>", "sockfile": "<path>"}` |
| Deregistration request | feeder to server | `{"action": "dereg", "name": "<name>"}` |
| Deregistration response | server to feeder | `{"action": "dereg", "name": "<name>"}` |
| Error response | server to feeder | `{"action": "error"}` |

### A.2 Server-feeder channel (socket given by `sockfile`, one JSON object per line)

| Message | Direction | JSON |
|---------|-----------|------|
| Default values | server to feeder | `{"action": "update", "defaultList": [{"path": "<path>", "default": "<value>"}, ...]}` |
| Set | server to feeder | `{"action": "set", "data": {"path": "<path>", "dp": {"value": "<value>", "ts": "<ts>"}}}` |
| Trigger request | server to feeder | `{"action": "subscribe", "path": ["<path>", ...]}` |
| Trigger request acknowledgement | feeder to server | `{"action": "subscribe", "status": "ok"}` |
| Trigger stop | server to feeder | `{"action": "unsubscribe", "path": ["<path>", ...]}` |
| Trigger | feeder to server | `{"action": "subscription", "path": "<path>"}` |

### A.3 State storage

| Operation | Side | Description |
|-----------|------|-------------|
| `Get(path)` | server | Returns `{"value": "<value>", "ts": "<ts>"}`. In-line error value if not available. |
| `Set(path, value)` | server | Hands a Set request to the feeder(s). Returns the timestamp, or empty on failure. |
| write datapoint | feeder | Stores `{"value": "<value>", "ts": "<ts>"}` for `path`. |

---

## Annex B: Implementation notes and known deviations in v3.3.0 (informative)

### B.1 Where the interface is implemented

| Part | Server | Feeder (feederv4) |
|------|--------|-------------------|
| State storage abstraction | `server/vissv2server/serviceMgr/storage_backend.go` (`StorageBackend`, adapters `sqliteBackend`, `redisBackend`, `memcacheBackend`, `iotdbBackend`, `noneBackend`); selection in `ServiceMgrInit` | `feeder/feeder-template/feederv4/feederv4.go`: `statestorageSet`, `sqliteSet`, `redisSet`, `memcacheSet` |
| Registration | `serviceMgr.go`: `initFeederRegServer`, `decodeFeederRegRequest`, `feederNameClash`, `connectToFeeder`, `updateFeederRegList` | `feederRegister`, `initVSSInterfaceMgr` |
| Channel framing | `feederReader`, `feederFrontend` (writes with `\n`) | `udsReader` (line scanner), `udsWriter` |
| Set | `handleServiceSet`, `handleServiceMultiSet`, `setVehicleData` | `processFeederServerMessage` (case `set`), `inFeederScope` |
| Defaults | `configureDefault`; files written by `utils.PopulateDefault` | `processFeederServerMessage` (case `update`) |
| Triggers | `feederFrontend`, `handleToFeederMessage`, `handleFromFeederMessage`, `decodeFeederMessage`, `checkRCFilterAndIssueMessages`, `curvelog.go` | `addNotifications`, `removeNotifications`, trigger in `initVSSInterfaceMgr` |
| Socket file registry | `utils/common.go`: `ReadUdsRegistrations`, `GetUdsPath`; `uds-registration.json` | - |

### B.2 Known deviations from the specified behavior

Where the reference implementation does something other than what this specification says, the specification
says what is intended, and the implementation is described here. They have been found by reading the code.
Those marked *(tested)* have also been reproduced by a test of the functions concerned.

The deviations D2-D4, D6, D7, D9-D12 and D14-D18 were found in release v3.3.0 and are corrected, see [B.2.2](#b22-corrected-deviations).
D13 is corrected for Redis, Memcached and SQLite, and remains for Apache IoTDB.
D19 and D20 were found when section 8.4.1 was written, and are not corrected.
The ones that remain are described below. They are known and accepted, their numbers are kept as they are referred to in discussions.

#### B.2.1 Remaining deviations

| # | Section | Deviation |
|---|---------|-----------|
| D1 | [4.2](#42-abstraction-in-the-server), [4.3](#43-data-model) | `Set` of the SQLite adapter does not deliver the request to the feeder. It writes the *desired* columns `d_value`/`d_ts` of the table, which no feeder in the repository reads. The IoTDB adapter inserts the value into IoTDB directly. Set requests therefore have no effect on a vehicle with these two state storages. Redis and Memcached follow the specification. |
| D5 | [7.5](#75-lifecycle) | A feeder that registers after a subscription was created gets no `subscribe` for the paths of it. |
| D8 | [5.5](#55-connection) | The delay before the server connects is a fixed 3 seconds, and the server tries once. The feeder template accepts one connection only. |
| D13 | [4.2](#42-abstraction-in-the-server) | The Apache IoTDB adapter does not follow the `Get` rules of section 4.2. If the query fails it returns `viss-inline:Data-not-available`, not `viss-inline:Database-error`, so an inaccessible database cannot be told from a signal without data. For a signal that has no data it returns an empty `value` and an empty `ts`, instead of `viss-inline:Data-not-available` and the current time, and the `ts` it returns for a signal that has data is the text of the IoTDB timestamp column, which is not in the format of [section 3.3](#33-datapoint). The other adapters (Redis, Memcached, SQLite) comply. |
| D19 | [8.4.1.4](#8414-how-to-add-a-vehicle-client-to-the-template), [8.3](#83-feeder-robustness) | The feeder template registers once. If the server is not running, `feederRegister` returns an empty socket file name and the template carries on with it, instead of retrying the registration, so the feeder never gets a connection from the server and has to be restarted. *(the empty result is tested, what follows is from reading the code)* |
| D20 | [8.4.1.2](#8412-the-interface) | A name from the vehicle client that is not in the map file is not dropped. The template writes a datapoint under that name, with the value `viss-inline:Data-conversion-failed`, to the state storage, so the vehicle's own signal names end up in the state storage. *(the conversion is tested, the write follows from reading the code)* |

#### B.2.2 Corrected deviations

Version 1.0.1 of this specification, and the changes to the reference implementation that were made together with it, correct the following.
The specification text already described the intended behavior, so these are changes to the implementation only.

| # | Section | Deviation in v3.3.0 | Correction |
|---|---------|---------------------|-----------|
| D2 | [6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement) | When a new subscription used only paths that already had triggers, the server sent `{"action": "subscribe", "path":}`, which is not valid JSON. | The message is not sent, and it is not counted in the probe of [7.4](#74-subscription-evaluation-and-polling-fallback). |
| D3 | [6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement) | When the server regarded triggers as not supported it forwarded the internal form of the subscribe message, with the additional members `variant` and `subscriptionId`. | Feeders only get the documented form. |
| D4 | [7.4](#74-subscription-evaluation-and-polling-fallback) | The count of five `subscribe` messages was never reset, so from the sixth subscription every second one was dropped, also when a feeder acknowledged. Those subscriptions got no triggers. | Only unacknowledged messages are counted, and an acknowledgement resets the count. |
| D6 | [3.4](#34-values), [6.3](#63-server-to-feeder-set) | The `set` message was built by string concatenation, so a value with `"` or `\`, or an array or struct value, gave invalid JSON that a feeder discards. | `path`, `value` and `ts` are JSON encoded. |
| D7 | [5.1](#51-overview) | All feeders shared channel slot 0, so the limit of five feeders was not enforced. | Each feeder gets a slot of its own, and a registration beyond the limit gets the error response. |
| D9 | [5.3](#53-messages) | A registration with a registered name got the error response, but the server added a second entry with that name. | The request is rejected, and nothing is added. |
| D10 | [5.3](#53-messages) | The deregistration response had the name unquoted, which is not valid JSON. | The name is quoted, and all names in responses are JSON encoded. |
| D11 | [6.4](#64-server-to-feeder-trigger-requests-and-acknowledgement) | A subscription that ended because the client connection was closed, or a token or consent was cancelled, did not make the server send `unsubscribe`, so the notification list of the feeder was not purged. | The server sends the same internal unsubscribe as for a client unsubscribe request. |
| D12 | [3.3](#33-datapoint), [8.2](#82-state-storage-deployment) | `redisVinFeeder` wrote the VIN as `{"val": ..., "ts": ...}`, so it was read as an empty value. | It writes `{"value": ..., "ts": ...}`. |
| D13 | [4.2](#42-abstraction-in-the-server) | A state storage that could not be read gave the `value` `Data-error` (SQLite) or `Database-error` (Redis, Memcached), without the prefix `viss-inline:`. | The Redis, Memcached and SQLite adapters return `viss-inline:Database-error`. The IoTDB adapter is unchanged, see B.2.1. |
| D14 | [5.4](#54-feeder-scope) | `inFeederScope` compared characters, so the scope `Vehicle` also included `VehicleX.Speed`. | It compares whole path segments. |
| D15 | [4.5](#45-adding-a-state-storage) | The feeder accepted `none` for `-d/--statestorage`, but terminated at startup. | `none` is removed from the selector. |
| D16 | [8.1](#81-socket-file-names-and-locations) | Redis was looked up with the root `*`, Memcached and history with `Vehicle`, and the docker registration file had the root `Vehicle`, so each file broke some lookups. | All lookups use `*`, and the docker file has the root `*`. |
| D17 | [6.2](#62-server-to-feeder-default-values) | The feeder template wrote all defaults it received, also those outside its scope. | It writes only the defaults of signals in its scope. |
| D18 | [7.3](#73-subscription-triggers) | The `range` and `change` filters were evaluated for the first path of a subscription only. | Every path is evaluated, with a baseline per path. |
### B.3 History of the feeder interface

From `feeder/README.md`. The versions are not backward compatible with each other, and this specification describes version 4.

| Feeder version | Change |
|----------------|--------|
| 1 | All interactions between server and feeder go via the state storage. |
| 2 | Data from Set requests are sent via UDS from the server to the feeder. |
| 3 | The feeder issues triggers to the server for certain subscription types after it has written the data to the state storage. |
| 4 | Several feeders; feeders register with the server at startup, and can deregister. |

