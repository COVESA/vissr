---
title: "VISSR Tools"
---

SwCs categorized as tools are used "off-line" to create artefacts that can then be used by the "on-line" SwCs such as the server or by feeders.

## Domain Conversion Tool
The DCT creates the following:
* Two files used by a feeder for instructions on how to convert signals between the northbound domain and a southbound domain.
* A file containing a YAML representation of the northbound domain, to be used as input to the VSS-Tools binary exporter.
The input to the DCT are three files:
* A YAML representation of signals of a northbound domain.
* A YAML representation of signals of a southbound domain.
* A YAML representation of pairs of signals from respective domain that the feeder should convert between.

The DCT directory contains a complete set of example files for VSS 6.1: Vehicle-VSSv6.1.yaml, Vehicle-CANv6.1.yaml and Map-VSSv6.1-CANv6.1.yaml.
With them the conversion files are created by the commands below, which can also be run without any prompts as all inputs are given as options.
```
go build
./DomainConversionTool -t import -f Vehicle-VSSv6.1.yaml
./DomainConversionTool -t import -f Vehicle-CANv6.1.yaml
./DomainConversionTool -t join -f Map-VSSv6.1-CANv6.1.yaml
./DomainConversionTool -t createfiles
```
The conversion file contains a capture period per signal (how often the feeder shall read it from the vehicle interface), taken from the properties normal-capture and fast-capture of the vehicle domain signals,
or from defaults that can be set with the options --normalcapture and --fastcapture. The file has a format version, and the option --cvtformat 1 creates the older format that the current feeders read.
The DCT also has a graphical user interface that guides through the steps (setup, import of the domains, join, creation of the feeder files and the VSS tree), shows the signals and signal pairs, explains why a pair could not be converted, and shows the part of the documentation that is relevant to the current step.
It is started with the command below, which prints an address to open in the browser.
```
./DomainConversionTool -t gui
```
For more information please see the README in the [DCT](https://github.com/covesa/vissr/tree/master/tools/DomainConversionTool) directory.


## VSS-Tools Binary Exporter
The VSS-Tools binary exporter is one of the exporters of the [COVESA/VSS-Tools](https://github.com/COVESA/vss-tools) repo.

However, running the tool is easiest done from the [COVESA/VSS](https://github.com/COVESA/vehicle_signal_specification/tree/master) repo.
After cloning the repo (make sure the VSS-Tools is included as a submodule) the binary exporter is run by issuing the command:
```
make binary
```
in the root directory.

However, that will create a binary format representation of the VSS standard tree.
If the binary exporter is to take another data model as input the make file will need to be modified.
The make file line related to the binary exporter that points to the input file (the last line below):
```
binary:
	gcc -shared -o ${TOOLSDIR}/binary/binarytool.so -fPIC ${TOOLSDIR}/binary/binarytool.c
	${TOOLSDIR}/vspec2binary.py --uuid -u ./spec/units.yaml ./spec/VehicleSignalSpecification.vspec vss_rel_$$(cat VERSION).binary
```
needs to be modified to point to the desired file, i.e. the part "./spec/VehicleSignalSpecification.vspec" needs to be changed.

The tool output, a file with the extension ".binary" will then have to be copied to the VISSR server directory, and renamed to "vss_vissv2.binary".
