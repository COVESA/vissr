![Status - Active](https://img.shields.io/static/v1?label=Status&message=Active&color=3FFF3A&style=for-the-badge)

# vehicle-information-service-specification-reference-implementation (VISSR)

[![License](https://img.shields.io/badge/License-MPL%202.0-blue.svg)](https://opensource.org/licenses/MPL-2.0)

### Maintainers

Ulf Björkengren - Ford Motor Company

Peter Winzell - Volvo Cars

# COVESA VISS Reference Implementation - VISSR 
This project provides a reference implementation of the released [COVESA VISSv2.0 specification](https://github.com/COVESA/vehicle-information-service-specification/releases/tag/v2.0) on the v2.0 branch,
the master branch contains reference implementations of the [VISSv3.0 and the subsequent VISSv3.1](https://github.com/COVESA/vissr/releases/tag/v3.1.0) specifications,
and of the [VISSv3.3](https://github.com/COVESA/vehicle-information-service-specification/releases/tag/v3.3) specification (see below).
The v3.2 branch contains a reference implementation of the [released VISSv3.2](https://github.com/COVESA/vehicle-information-service-specification/releases/tag/v3.2) specification.

# Tutorial
A tutorial can be found <a href="https://covesa.github.io/vissr/">here</a>.

## VISSv3.3 new features
* Support for the HIM Data profile, see the Profiles chapter of the VISSv3.3 Core specification.
  * The Data profile is identical to the VehicleData profile except that the node types attribute and sensor are named `ro` (read-only), and actuator is named `rw` (read-write). A tree that has a domain ending with `.Data` in the viss.him file is a Data profile tree. The binary tree is generated with the HIM version of the vss-tools, using the option `vspec --profile data export binary`.
  * A server may manage trees of both profiles at the same time, and one request may address signals in trees of both profiles (multiple tree addressability Read, multiple data Update). Only `rw` nodes (`actuator` in the VehicleData profile) can be updated, and the metadata of a Data profile tree presents the node types as `ro`/`rw`.
  * The example tree resources/DataSpecification-example.vspec (the `Driver` tree) is included in the default viss.him. The testClient issues requests for it when started with `-i data`, see `runtest-data.sh`.
  * The node type handling is done by the functions in utils/nodetypes.go, e.g. `IsWritableType`. Code that needs to know if a node can be written to shall use them instead of comparing with `ACTUATOR`.
* Multiple data Update and multiple tree addressability Read over HTTP, see the HTTPS section of the VISSv3.3 Transport specification. The wildcard restriction of the multiple tree addressability Read, and the JSON schema, are aligned with the specification.
* `Server.Support.Profile` in the Server tree lists the supported profiles, here `vehicledata` and `data`.
## VISSv3.2 new features
* Multi-signal Get/Set: a single "get" or "set" request can now address an array of signals (potentially spanning multiple HIM trees) via a top-level "data" field, instead of the single "path" field.
  * Get: `{"action":"get","data":["Vehicle.Speed","Trailer1.Cargo.Hold1.Temperature"],"requestId":"1"}`
  * Set: `{"action":"set","data":[{"path":"Vehicle.Powertrain.Transmission.PerformanceMode","value":"sport"}],"requestId":"2"}`
  * Multi-signal Get and Set are supported over WebSocket, MQTT, UDS, and gRPC (via the additive `MultiGetRequest`/`MultiSetRequest` RPCs, so existing v3.1 `GetRequest`/`SetRequest` clients and servers remain wire compatible), and over HTTP. Over HTTP the request is a `POST` to the root path (`/`) with the `data` array as body, e.g. `{"data":["Vehicle.Speed","Trailer1.Cargo.Hold1.Temperature"]}` for a Get and `{"data":[{"path":"Vehicle.Powertrain.Transmission.PerformanceMode","value":"sport"}]}` for a Set. The server tells them apart by the type of the array elements (paths or path/value objects). HTTP support is specified in VISS v3.3 ([v3.3rc1](https://github.com/COVESA/vehicle-information-service-specification/releases/tag/v3.3rc1)).
  * The HTTP manager sets the HTTP status code from the error number of an error response, e.g. 404 for `unavailable_data`, instead of always returning 200.
* Discovery: a new dedicated "discover" action for retrieving metadata about vehicle signals (Signal Discovery) or about the set of trees the server manages (Forest Discovery), supplementing the pre-existing "metadata" filter variant on a Read request.
  * Signal Discovery: `{"action":"discover","path":"Vehicle.Powertrain.FuelSystem","depth":"2","requestId":"3"}`
  * Forest Discovery: `{"action":"discover","path":"HIM","depth":"0","requestId":"4"}` (path may also address a single tree, e.g. `"HIM.Vehicle"`)

## VISSv3.1 new features
* Support for the HIM Vehicle data profile.
  * This enables VISS to support not only the VSS tree but also other trees that are defined using the vspec syntax.
  * It also enables a set of trees to be exposed to clients.
* Support for the Unix Domain Socket transport protocol.
* Support for Set request out-of-order evaluation (Issue#100). //Not yet implemented on VISSR

## VISSv3.0 new features
* Multiple tree support. The server can be configured to manage multiple trees that a client can access.
* Server capabilities. A Server tree can be accessed by clients.
* File transfer. Upload/download of files is available on Websocket.
* Data compression. Request local path compression and Request relative timestamp compression is available on Websocket.
* Protobuf encoding is available on Websocket.
* gRPC support. This wa already available on an experimental level in VISSR @v2.0.
* JSON scheme used to validate client requests.
* Support for the VSS struct datatype.
* Error responses due to JSON scheme errors contain a description generated by the JSON scheme validator.

### Non-backwards compatible changes from VISSv2.0
* The filter keyname "type" is changed to "variant".
* The filter variants "static-metadata" and "dynamic-metadata" are replaced by the variant "metadata".
* The "subscriptionId" parameter in unsubscribe response messages is deleted.
* The error object keyword "message" is changed to "description".
* The error:decription values are not normative any more.

## VISSv2.0 features
* HTTP/Websocket/MQTT(incl app-level protocol on top).
* Get/Set/Subscribe/Unsubscribe methods (Subscribe/Unsubscribe not available over HTTP).
* Filters supported are Timebased/Change/Range/Curvelog/Paths/Metadata (History currently inactivated).
* Access control including RBAC support and policy document usage as per specification.
* Consent support. The server may connect to an External Consent Framework and together realize consent functionality.

### Non-spec features
* Unix domain sockets is supported. Payload formats are identical to Websocket format. Socket file name is /var/tmp/vissv2/udsMgr.sock.
* HTTP, Websocket, and gRPC can be configured to run with/without TLS.
* gRCP is supported also by the v2.0 server implementation (not in v2.0 spec).
* SwCs such as feeder and datastore are available to realize a complete tech stack from client to the vehicle "native" domain.
* Tool for realizing a data mapping between the "VSS domain" and the vehicle "native" domain (e.g. between VSS and CAN data).

## Quick start
Three shell scripts are available for a quick start of trying out the VISSR tech stack.
System dependencies such as having a Go build system installed must first be fulfilled.
* runtest.sh: This script builds and runs the server and the feederv3 simulating some signals,
then it runs the testclient and displays its request messages and the associated response messages.
The testclient issues the requests in the file testRequests-vehicleData.json, i.e. this tests the VehicleData profile.
* runtest-data.sh: The same as runtest.sh, but the testclient issues the requests in the file testRequests-data.json to test the Data profile.
* runstack.sh: This script builds and runs the server and the feederv3 simulating some signals,
enabling any client implementation to connect to the server.

The scripts start a local Mosquitto MQTT broker in a Docker container (so Docker must be installed),
and `stopme` stops it again, e.g. `./runtest.sh stopme`.
To use the public test.mosquitto.org broker instead, set the MQTT_BROKER_ADDR environment variable,
e.g. `MQTT_BROKER_ADDR=test.mosquitto.org ./runtest.sh startme`.

See the tutorial for more information.

## Unit  testing
Described in [TESTING.md](https://github.com/COVESA/vissr/blob/master/TESTING.md).

## Branch policy
The main principle is that the master branch shall featurewise be in synch with the latest version of the VISS specification.
Experimental features that are not supported in the specification shall be kept on topic branches.
If/when the experimental features on a topic branch become supported in the specification then the branch shall be merged to the master branch.
The list below shows the current set of branches.
* master: features that are not dependent on new features introduced on the branches below.
* v3.1.5: features related to DDS support. Branched off master.
* v3.2: features related to VISS Service profile support. Branched off master.
* v4.0: features related to VDM support. Branched off v3.2.

Features pushed to master shall be merged to the v3.1.5, v3.2 and v4.0 branches.
Features pushed to v3.1.5 shall be merged to the v3.2 and v4.0 branches.
Features pushed to v3.2 shall be merged to the v4.0 branch.

## Contributors
VISSR is an open standard and we invite anybody to contribute. Currently VISSR contains - among others - significant  contributions from

 - [Volvo Cars](https://www.volvocars.com/)
 - [Geotab Inc](https://www.geotab.com/about/)
 - [Ford Motor Company](https://www.ford.com/)
 - [Mitsubishi Electric](https://www.mitsubishielectric.com/en/)
