/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in this repository are licensed under the
* provisions of the license provided by the LICENSE file in this repository.
*
*
* Profile independent classification of HIM node types.
*
* The HIM VehicleData profile names its signal node types sensor, attribute and actuator,
* the HIM Data profile names them ro (read-only) and rw (read-write). The two profiles are in
* all aspects identical except for this naming, see the Profiles chapter of the VISSv3.3 Core
* specification, which maps attribute and sensor to ro, and actuator to rw.
* Code that needs to know if a node can be written to must therefore not compare the node type
* with ACTUATOR (or SENSOR), it shall use the functions below, which are valid for both profiles.
**/

package utils

// Names of the HIM profiles as they are listed by the Server.Support.Profile node of the
// server capabilities tree, see the Server Feature Naming chapter of the VISSv3.3 Core specification.
const (
    PROFILE_VEHICLEDATA = "vehicledata"
    PROFILE_DATA = "data"
)

// IsWritableType returns true for the node types that an Update request can write to,
// i.e. actuator in the VehicleData profile and rw in the Data profile.
func IsWritableType(nodeType NodeTypes_t) bool {
    return nodeType == ACTUATOR || nodeType == RW
}

// IsReadOnlyType returns true for the signal node types that cannot be written to by an Update request,
// i.e. sensor and attribute in the VehicleData profile, and ro in the Data profile.
func IsReadOnlyType(nodeType NodeTypes_t) bool {
    return nodeType == SENSOR || nodeType == ATTRIBUTE || nodeType == RO
}

// IsUploadFileType returns true for the node types that represent a file resource that can be uploaded
// from the server to a client, i.e. sensor in the VehicleData profile and ro in the Data profile.
// A file resource that can be downloaded to the server is represented by a node type for which IsWritableType is true.
func IsUploadFileType(nodeType NodeTypes_t) bool {
    return nodeType == SENSOR || nodeType == RO
}

// ProfileOfNodeType returns the name of the HIM profile that a signal node type belongs to,
// or "" if the node type is common to several profiles (e.g. branch) or belongs to neither of them.
func ProfileOfNodeType(nodeType NodeTypes_t) string {
    switch nodeType {
    case SENSOR, ACTUATOR, ATTRIBUTE:
        return PROFILE_VEHICLEDATA
    case RO, RW:
        return PROFILE_DATA
    }
    return ""
}
