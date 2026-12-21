# Domain Conversion Tool (DCT)
It is the responsibility of the feeder to convert a data point that is transitioning between the northbound "VSS domain" and the southbound "Vehicle domain".
The instructions for how a specific data point shall be converted are read by the feeder at startup from files containing this information.
The creation of these files is done "off line" by the DCT.
The input to DCT for how to generate these files comes from three YAML files:
* A file containing the description of signals for the northbound side (VSS domain).
* A file containing the description of signals for the southbound side (Vehicle domain).
* A file containing a mapping of signals from respective domain.

## Input files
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
It uses a pure Go SQLite driver (modernc.org/sqlite), so no C compiler is needed to build it.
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
| `--normalcapture` | `join`: the normal capture period for vehicle signals that do not define `normal-capture`, default 50 ms. |
| `--fastcapture` | `join`: the fast capture period for vehicle signals that do not define `fast-capture`, default 10 ms. |
| `--cvtformat` | `createfiles`: the version of the conversion file format, 1 or 2. Default is 2. See [Conversion file format](#conversion-file-format). |

The capture periods are given as a number of milliseconds, optionally followed by the unit `ms` or `s`, e.g. `100`, `100ms` or `2s`. The value 0 means that the feeder shall not issue read requests.

If an input that has an option is not given, the tool asks for it, so that it can still be used interactively. Answers are read as complete lines, so file names can contain spaces.
When all inputs are given as options the tool does not read any input, and can be used from scripts or from other programs.
The tool returns exit code 0 only if the operation completed without any problem. Failures, and also signal pairs that could not be joined, give exit code 1 and a message on standard error.

## Work flow
The typical work flow of the DCT to create the files needed by the feeder and the server to configure a complete "end-to-end" VISSv2 tech stack
(from VISSv2 client to Vehicle interface client) is the following.
1. Create the northbound and southbound domain signal description files.
2. Create the mapping file that maps together selected signals from the northbound and southbound domains.
3. Import the northbound domain: `-t import -f Vehicle-VSSv6.1.yaml`
4. Import the southbound domain: `-t import -f Vehicle-CANv6.1.yaml`
5. Join northbound and southbound domain signals according to the mapping data: `-t join -f Map-VSSv6.1-CANv6.1.yaml`
6. Create the feeder conversion instruction file of the joined signals: `-t createfiles`
7. Apply the YAML format datamodel from 5. as input to the binary exporter of the VSS-Tools.

The graphical user interface, see [Graphical user interface](#graphical-user-interface), guides through these steps.

### Steps 1 and 2: Prepare the input files
Steps 1. and 2. do not involve the DCT, how these files are created is not described here, but see the scripts in the DomainDataScripts directory.
These files must not be created from scratch every time, the domain signal description files can be a superset of what is being mapped.<br>

### Steps 3 and 4: Import the domains
Steps 3. and 4. are not needed if the domains already have been imported. Additional signals can be imported to an already imported domain.
Duplicates of already imported signals are ignored, the DCT reports how many there were.<br>

### Step 5: Join the domains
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

Step 5. also assigns the capture periods, see [Capture periods](#capture-periods). They are stored in the conversion preparation table in the column "captureMs", and are written to the conversion file by step 6.

### Step 6: Create the feeder files
Step 6. could have been merged with step 5., but as mentioned the tool may fail in some cases,
and then this separation makes it possible to inspect the "conversionIndex" column of the Conversion preparation table before eventually creating the main
conversion instruction file. When created, the file is given the name "nbd-sbd.cvt", where nbd and sbd are the names of the northbound and southbound domains, respectively.
The format of the file is selected by `--cvtformat`, see [Conversion file format](#conversion-file-format).
It is created for the domains of the most recent join, and it is an error to run `createfiles` before any join. The tool warns about signals having an unsupported type or datatype, or a failed conversion,
and refuses to create the file if a signal name is too long for the file format (max 255 bytes).

### Step 7: Create the VSS binary tree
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

## Graphical user interface
DCT has a graphical user interface that guides through the steps of the work flow. It is a web page that is served by DCT itself to the browser of the same computer, nothing has to be installed besides DCT.
```
./DomainConversionTool -t gui
```
The tool prints the address (http://127.0.0.1:port/) and opens the browser, `--port` selects the port and `--nobrowser` does not open the browser. The options `-d`, `-o` and `-u` set the starting values of the database, the output directory and the unit scaling file.
The interface does the same things as the commands above, by calling the same code.

The page has the steps of the work flow in a bar at the top, and the help panel on the right shows the part of this document that is relevant to the current step.
* **1. Setup** selects the database file, the directory for the generated files, and the unit scaling file, and shows what the database contains.
* **2. Import** selects the domain files, tells what each file is before it is imported, and lists the imported domains. A domain can be opened to browse its signals.
* **3. Join** selects the mapping file, checks it against the imported domains, and sets the capture period defaults. The result shows every signal pair, with the conversion that was selected for it. Pairs that failed, and the reason, are listed.
* **4. Create files** selects the format of the conversion file, creates it, and can show the content of the file.
* **5. VSS tree** shows the generated datamodel file and the command for creating the binary tree with the VSS-tools. The datamodel of a single imported domain can also be created.

A step can be used when what it needs has been done in the earlier steps, and the reason is shown when it cannot. The generated files can be downloaded from the page.
The server only accepts connections from the computer that it runs on, and the page only works with the access key that is part of the address that the tool prints. It reads and writes the files that the user that started it can access, so it shall not be exposed on a network.
## Input format
The input files are read with a YAML parser, so any valid YAML is accepted, including comments, quoted values, multi-line values and arrays written as `[elem1, .., elemN]`.
The properties that are stored by DCT are `type`, `datatype`, `unit`, `min`, `max`, `default`, `allowed`, `uuid`, `description` and `comment`, and for vehicle domain signals `normal-capture` and `fast-capture`.
Other properties, e.g. `deprecation` and `enum`, are not stored and are listed in a message after the import.
Signals of type `branch` are ignored. `type` is `sensor`, `actuator` or `attribute`, or the HIM Data profile types `ro` and `rw`.

## Capture periods
The conversion file tells the feeder how often it shall read each signal from the vehicle interface, the capture period.
Two periods are defined, a *normal* period and a *fast* period, e.g. for use when a signal is subscribed to, or at vehicle startup. The properties are given
for the signals of the **vehicle domain** (southbound) file, in the node data of the signal:
```
ADAS_ABS_IsEnabled:
  datatype: boolean
  type: actuator
  normal-capture: 100     # milliseconds
  fast-capture: 20ms
Speed:
  datatype: float
  type: sensor
  normal-capture: 2s      # seconds
  fast-capture: 0         # 0 means that the feeder shall not issue read requests
```
* A value is a whole number of milliseconds, optionally followed by `ms` or `s`. The value 0 means that no read requests shall be issued by the feeder.
Values of 15 s or more must be a whole number of seconds, and the longest period is 50535 s. An invalid value is an error at import, it is never replaced by a default.
* If a vehicle signal does not define one or both properties, the tool assigns a default. The built in defaults are **50 ms** for normal and **10 ms** for fast capture,
and they can be changed for a run of `join` with `--normalcapture` and `--fastcapture`. A value given in the file always takes precedence over the defaults.
* The properties are stored by `import` in the domain table. When an already imported file is imported again, the capture periods in it update the stored values, which
makes it possible to add them later. No other property of an already imported signal is changed by that.
* The properties are ignored in the northbound domain file (with a message at `join`), and are not written to the datamodel file.
* `join` warns if the fast period of a signal is longer than its normal period (unless the normal period is 0).

The field of the conversion file is a uint16 named `capturePeriod`, with this interpretation:

| Value | Meaning |
|---|---|
| 0 | The feeder shall not issue read requests on the signal |
| 1 - 14999 | The period in milliseconds |
| 15000 | Reserved, never written by DCT, a reader shall treat it as invalid |
| 15001 - 65535 | The period in seconds after subtracting 15000, i.e. 1 - 50535 s |

DCT writes periods of 15 s and above in seconds, and shorter periods in milliseconds.
The field is present for every record, but it is only relevant for the vehicle signals. The record of a vehicle signal holds its **normal** period.
The record of the northbound signal that it is paired with holds the **fast** period of the vehicle signal. A feeder finds both through `mapIndex`.

## Conversion file format
The format of the conversion file (`.cvt`) is versioned. DCT writes the newest version by default, and `--cvtformat` selects the version to write.

| Version | Description |
|---|---|
| 1 | The original format. It has no header and no capture period. |
| 2 | Version 1 with a header, and the field `capturePeriod` added to every record. |

All integers are little endian. A record in version 1 is
```
mapIndex uint16 | nameLength uint8 | name (nameLength bytes) | type uint8 | datatype uint8 | convertIndex uint16
```
Version 2 starts with a 9 byte header, followed by the records, in which `capturePeriod uint16` is added at the end:
```
0xFF 0xFF 0x00 | 'C' 'V' 'T' | formatVersion uint8 | recordCount uint16
```
and then `recordCount` records:
```
mapIndex uint16 | nameLength uint8 | name | type uint8 | datatype uint8 | convertIndex uint16 | capturePeriod uint16
```
The records are sorted by name. `mapIndex` is the index in the file of the other signal of the pair. `type` is 0 for sensor, 1 for actuator and 2 for attribute.
`datatype` is the index of the datatype, see `datatypeIndex` in dct_output.go.

A reader tells the versions apart by the first three bytes. A version 1 file starts with a record, and DCT never writes a record with `mapIndex` 65535 and an empty name,
so the bytes `FF FF 00` can only be the header of a later version. A reader must reject a version that it does not know. A new version adds fields at the end of the header or the records,
and gets a new version number. The version byte is the only thing that decides the layout.

### Compatibility with the feeders
The feeder that the capture period is designed for is feederv4, which has not been updated yet. The feeders that exist today (feederv2, feederv3, feederv4 and feeder-evic)
all read version 1 only, and none of them reads or acts on the capture period. They have not been tested with every file DCT can write, only with the shipped VSS 6.1 data. Known gaps:
* A version 2 file is read as an empty list of signals, as the header looks like a record with an empty name, which ends the reading. Wrong data is never read.
  feederv2, feederv3 and feeder-evic then stop at startup with an error. feederv4 starts, but does no mapping or conversion of the data it handles.
* No feeder issues read requests based on the capture period, and none of them has a field for it in its in-memory list.
* The version of the file is not checked by any feeder, which is why a later version is detected by the empty list only.

**Use `--cvtformat 1` to create files for the feeders that have not been updated.** The files that already exist (for example the `VssVehicle.cvt` of the feeder templates) are version 1 and stay valid.

A feeder that supports version 2 can read both versions, by checking the first three bytes of the file as described above, and then reading the records with or without the `capturePeriod` field.
In a version 1 file the capture period is not defined, and the feeder shall then use its own default behavior.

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
 * The capture periods only control what is written to the conversion file. What the feeder does with them is up to the feeder.
 * A database created by an earlier version of DCT is upgraded when it is opened, and the data in it is kept. The join must however be done again before creating a version 2 file.
 * Only one join at a time is kept in the database; `createfiles` creates the file for the latest join.
