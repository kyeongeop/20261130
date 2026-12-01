#pragma once

#include "component.hpp"
#include "firmware.hpp"

namespace fw {

// Extracts components from package-manager metadata inside the image:
//   - opkg/dpkg status files (var/lib/opkg/status, var/lib/dpkg/status,
//     usr/lib/opkg/status): "Package:" / "Version:" deb822 stanzas
//   - apk installed db (lib/apk/db/installed): "P:"/"V:" records
//   - package files *.ipk / *.opk / *.deb stored in the image
void extract_packages(const FirmwareImage& image, Inventory& out);

} // namespace fw
