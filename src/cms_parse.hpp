#pragma once

#include "cms.hpp"

#include <string_view>

namespace firmware_verifier {

CmsInspection parse_cms_print(std::string_view text);
SignerInfo parse_x509_text(std::string_view text);

}  // namespace firmware_verifier
