# VISS Southbound API specification

**Version 1.1.0**

This directory contains the specification of the VISSR southbound API, that is the interface between the VISSR
server and the south side components: the feeder(s) and the state storage.

The northbound API, between a client and the server, is defined by the
[VISS specification](https://github.com/COVESA/vehicle-information-service-specification).
The southbound API has so far not been formally defined, this document is derived from reading the VISSR server
(`server/vissv2server/serviceMgr`) and feeder (`feeder/feeder-template/feederv4`) code, release v3.3.0.

* [Specification](viss-southbound-api.md)

**If you only implement the vehicle client** of the feeder template `feederv4`, which is the shortest way to connect the VISSR tech stack to a vehicle system, you only need to read [section 8.4.1](viss-southbound-api.md#841-vehicle-client-interface-implementation). The rest of the document describes what the template already does.
