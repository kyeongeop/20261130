#pragma once

#include "component.hpp"
#include "firmware.hpp"

namespace fw {

// Extracts components from explicit manifest files inside the image:
//   - JSON manifests: any of manifest.json, *.manifest.json,
//     fw-manifest.json with {"components":[{"name","version"}, ...]}
//   - line manifests: *.manifest / MANIFEST files with
//     "name version" or "name=version" per line ('#' comments allowed)
void extract_manifests(const FirmwareImage& image, Inventory& out);

} // namespace fw
