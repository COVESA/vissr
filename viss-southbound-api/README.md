# VISS Southbound API specification

**Version 1.0.1**

This directory contains the specification of the VISSR southbound API, that is the interface between the VISSR
server and the south side components: the feeder(s) and the state storage.

The northbound API, between a client and the server, is defined by the
[VISS specification](https://github.com/COVESA/vehicle-information-service-specification).
The southbound API has so far not been formally defined, this document is derived from reading the VISSR server
(`server/vissv2server/serviceMgr`) and feeder (`feeder/feeder-template/feederv4`) code, release v3.3.0.

* [Specification](viss-southbound-api.md)
