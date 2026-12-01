#pragma once

#include "component.hpp"
#include "firmware.hpp"

namespace fw {

// Extracts components from binary evidence inside the image:
//   - well-known version banners embedded in binaries ("BusyBox v1.36.1",
//     "OpenSSL 3.0.13", "Linux version 6.1.0", ...)
//   - shared-library SONAMEs carrying a full version (libfoo.so.1.2.3)
//   - known executables without any version marker are reported with an
//     empty version (they surface as "unknown" in the comparison; the
//     version is never guessed)
void extract_binary(const FirmwareImage& image, Inventory& out);

} // namespace fw
