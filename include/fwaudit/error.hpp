#pragma once

#include <stdexcept>
#include <string>

namespace fwaudit {

class Error : public std::runtime_error {
public:
    explicit Error(std::string message)
        : std::runtime_error(std::move(message)) {}
};

} // namespace fwaudit
