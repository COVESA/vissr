# Domain Conversion Tool (DCT)
It is the responsibility of the feeder to convert a data point that is transitioning between the northbound "VSS domain" and the southbound "Vehicle domain".
The instructions for how a specific data point shall be converted are read by the feeder at startup from files containing this information.
The creation of these files is done "off line" by the DCT.
The input to DCT for how to generate these files comes from three YAML files:
* A file containing the description of signals for the northbound side (VSS domain).
* A file containing the description of signals for the southbound side (Vehicle domain).
* A file containing a mapping of signals from respective domain.

The description must use the syntax as specified by VSS. It can contain a complete tree with branches, or only the leaf nodes. Branches are ignored by the import.
Before the signal descriptions there should be a line giving the name of the domain:<br>
Domain: name-of-domain<br>
(If it is missing, the name can be given on the command line with the `-n` option.)
An example of a southbound domain description is shown in the figure below.
![Southbound domain signal definitions](/pics/Southbound-domain-signals.png?pct=75)<br>
The mapping file must first define the names of the northbound and southbound domains, respectively:<br>
NorthBoundDomain: name-of-domain<br>
SouthBoundDomain: name-of-domain<br>
This is followed by the Mapping array of elements that each contain the North signal name and the South signal name that creates a mapping pair.<br>
Mapping:<br>
- North: signal-name<br>
  South: signal-name<br>
- North: signal-name<br>
  South: signal-name<br>

An example of a mapping file is shown below.<br>
![Signal mapping example](/pics/Signal-mapping.png?pct=75)<br>
The DCT directory contains the following example files, describing the 1389 signals of VSS release 6.1:<br>
* Vehicle-VSSv6.1.yaml // A northbound domain example. A VSS-tools YAML export of the VSS 6.1 release, in which the branch nodes have been removed.
* Vehicle-CANv6.1.yaml // A southbound domain example, generated from the northbound file by the scripts in the DomainDataScripts directory.
* Map-VSSv6.1-CANv6.1.yaml // The mapping file for the two domains above.

For scaling due to different units representing the data of the two domains the DCT reads a file containing linear scaling coefficients, `UnitScaling.yaml`.
For each pair of units it gives the coefficients A and B of `unit2 = A * unit1 + B`. A pair can be used in both directions, and A must not be 0.
This file can be augmented with more unit scalings than its current examples. A different file can be selected with the `-u` option.

## Running DCT
DCT is a Go program that is built and started from this directory, as it by default reads `UnitScaling.yaml` from the current directory.
```
go build
./DomainConversionTool -t <task> [options]
```
The operations are selected by the `-t` option, which is one of:
* domains // lists the domains that have been imported by the tool, i. e. that are stored in tables of the tool database.
* datamodel // creates a VSS-tools YAML file, `Datamodel-<domain>.yaml`, from one of the imported domains. It can contain a complete tree (with branches), or leaf signals only.
* import // reads a file containing signal descriptions of a domain and stores it in a table given the name of the domain. This is the default task.
* join // creates a conversion preparation table according to a mapping file, using data from domain tables in the DB.
* createfiles // creates the feeder instruction file for the domains that are mapped in the conversion preparation table.

Further options:

| Option | Meaning |
|---|---|
| `-d`, `--dbfile` | The database file, default `DCT.db`. It is created if it does not exist. |
| `-f`, `--file` | The input file: the domain description for `import`, the mapping file for `join`. |
| `-n`, `--domain` | `import`: the domain name, overriding the `Domain:` line of the file. `datamodel`: the domain to create the file for. |
| `-c`, `--content` | `datamodel`: `complete` (with branches) or `leaf`. |
| `-o`, `--outdir` | The directory for generated files, default is the current directory. It is created if needed. |
| `-u`, `--unitscaling` | The unit scaling file used by `join`, default `UnitScaling.yaml`. |

If an input that has an option is not given, the tool asks for it, so that it can still be used interactively. Answers are read as complete lines, so file names can contain spaces.
When all inputs are given as options the tool does not read any input, and can be used from scripts or from other programs.
The tool returns exit code 0 only if the operation completed without any problem. Failures, and also signal pairs that could not be joined, give exit code 1 and a message on standard error.

The typical work flow of the DCT to create the files needed by the feeder and the server to configure a complete "end-to-end" VISSv2 tech stack
(from VISSv2 client to Vehicle interface client) is the following.
1. Create the northbound and southbound domain signal description files.
2. Create the mapping file that maps together selected signals from the northbound and southbound domains.
3. Import the northbound domain: `-t import -f Vehicle-VSSv6.1.yaml`
4. Import the southbound domain: `-t import -f Vehicle-CANv6.1.yaml`
5. Join northbound and southbound domain signals according to the mapping data: `-t join -f Map-VSSv6.1-CANv6.1.yaml`
6. Create the feeder conversion instruction file of the joined signals: `-t createfiles`
7. Apply the YAML format datamodel from 5. as input to the binary exporter of the VSS-Tools.

Steps 1. and 2. do not involve the DCT, how these files are created is not described here, but see the scripts in the DomainDataScripts directory.
These files must not be created from scratch every time, the domain signal description files can be a superset of what is being mapped.<br>

Steps 3. and 4. are not needed if the domains already have been imported. Additional signals can be imported to an already imported domain.
Duplicates of already imported signals are ignored, the DCT reports how many there were.<br>

Step 5. reads data from the domain signals tables as specified by the mapping file and populates a Conversion preparation table.
The mapping file is checked before it is used: a signal that is mapped more than once, or a name that occurs on both the northbound and the southbound side, is an error.
Mapping entries whose signals cannot be found in the imported domains are reported and skipped.
This table has a column named "conversionIndex" which must not contain the value 65535. If it does, the DCT has not been able to define the conversion for a pair of signals,
and the reason is reported for each such pair, for example that no unit scaling is defined for the units of the signals, or that the allowed values of the signals do not match.
Resolving this means correcting the signal descriptions or the mapping, adding the unit scaling to `UnitScaling.yaml`, or deleting the mapping entry for the signal pair.
The last option means that the signal pair cannot be converted by the feeder, and is thus not accessible to the VISSv2 client.
The table can be inspected using any tool that can browse an SQLite database before continuing with the next step. The join is done in one transaction, if it fails nothing of the earlier join is lost.
Step 5. also creates two files:
* A JSON file containing feeder information related to the feeder scaling operation.
It is given the name "Scaling-nbd-sbd.json", where nbd and sbd are the northbound and southbound domain names respectively.
* A YAML file containing the datamodel for the mapping signals related to the northbound domain.
It is given the name "Datamodel-nbd-sbd.yaml", where nbd and sbd are the northbound and southbound domain names respectively.

For more information about the content of these files, see the feeder README<br>

Step 6. could have been merged with step 5., but as mentioned the tool may fail in some cases,
and then this separation makes it possible to inspect the "conversionIndex" column of the Conversion preparation table before eventually creating the main
conversion instruction file. When created, the file is given the name "nbd-sbd.cvt", where nbd and sbd are the names of the northbound and southbound domains, respectively.
It is created for the domains of the most recent join, and it is an error to run `createfiles` before any join. The tool warns about signals having an unsupported type or datatype, or a failed conversion,
and refuses to create the file if a signal name is too long for the file format (max 255 bytes).

Step 7. creates the binary tree representation of the northbound domain, which should then be stored in the directory of the VISSv2 server executable, renamed to "vss_vissv2.binary".
The VSS-tools exporter needs to know the units and quantities that are used by the datamodel, which is done by pointing it to the `units.yaml` and `quantities.yaml` files of the VSS release
with its `-u` and `-q` options. As an example, for the file generated by step 5. above:
```
vspec export binary --vspec Datamodel-VSSv6.1-CANv6.1.yaml -u units.yaml -q quantities.yaml --output vss_vissv2.binary
```
(the exact syntax depends on the version of the VSS-tools).

The other two files that were generated by the DCT are stored in the directory of the feeder executable. The feeder can at startup be configured to read their given file names,
or else the files can be renamed to the names that the feeder tries to read per default, "VssVehicle.cvt" and "VssVehicleScaling.json".

For more information about the files, see the README in the [feeder-template](https://github.com/COVESA/vissr/tree/master/feeder/feeder-template) directory.

## Input format
The input files are read with a YAML parser, so any valid YAML is accepted, including comments, quoted values, multi-line values and arrays written as `[elem1, .., elemN]`.
The properties that are stored by DCT are `type`, `datatype`, `unit`, `min`, `max`, `default`, `allowed`, `uuid`, `description` and `comment`.
Other properties, e.g. `deprecation` and `enum`, are not stored and are listed in a message after the import.
Signals of type `branch` are ignored. `type` is `sensor`, `actuator` or `attribute`, or the HIM Data profile types `ro` and `rw`.

## Conversion
The conversion of a pair of signals is selected in the following order:
1. If the northbound datatype is `boolean` and the southbound signal has no allowed values, the boolean conversion is used. The southbound side is then the strings "0" and "1" for false and true.
2. If both signals have allowed values, the values are paired in the order they are listed, which requires the same number of values in the same order, and no value repeated within a domain.
3. If the signals have the same unit, or no unit, no conversion is done.
4. If the units differ, the linear scaling for the pair of units is taken from `UnitScaling.yaml`.

Any other combination fails with conversionIndex 65535. A warning is given if the datatypes of the two signals differ, as the feeder does not convert datatypes.

## DCT limitations
This version of the DCT has some known limitations that are expected to be mitigated in later versions.
 * Signals from respective domains with number datatypes should have the same datatype, i.e. a uint8 in the northbound domain should be mapped to a uint8 in the southbound domain. DCT gives a warning otherwise.
 * Signals with allowed data restrictions must be defined with its elements in the same order in both domains, and with the same number of elements.
 As an example, if the first defined element in one domain logically represents OFF then the first element in the other domain must also logically represent OFF.
 * The unit scaling is limited to the definitions in the UnitScaling.yaml file.
 * It is not possible to delete either single data point entries in a domain, nor entire domains. This can of course be done by using some other SQLite tool capable of it.
 * Signals having array datatypes can be written to the conversion file, but there is no conversion of the elements. Arrays can only be mapped with no conversion.
 * Only one join at a time is kept in the database; `createfiles` creates the file for the latest join.
