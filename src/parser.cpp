#include "parser.h"

#include <algorithm>
#include <cstdint>
#include <cstring>
#include <string>
#include <string_view>
#include <vector>

namespace lab {
namespace {

long parse_number(std::string_view text) {
    long value = 0;
    for (char c : text) {
        if (c < '0' || c > '9') {
            break;
        }
        value = value * 10 + (c - '0');
        if (value > 1000000) {
            return 1000000;
        }
    }
    return value;
}

struct Field {
    std::string_view key;
    std::string_view value;
};

std::vector<Field> split_fields(std::string_view record) {
    std::vector<Field> fields;
    std::size_t pos = 0;
    while (pos <= record.size()) {
        std::size_t end = record.find('|', pos);
        if (end == std::string_view::npos) {
            end = record.size();
        }
        std::string_view token = record.substr(pos, end - pos);
        std::size_t equals = token.find('=');
        if (equals == std::string_view::npos) {
            fields.push_back({token, std::string_view{}});
        } else {
            fields.push_back(
                {token.substr(0, equals), token.substr(equals + 1)});
        }
        if (end == record.size()) {
            break;
        }
        pos = end + 1;
    }
    return fields;
}

} // namespace

int run_parser(const std::uint8_t* data, std::size_t size) {
    int checksum = 0;
    std::string_view input(reinterpret_cast<const char*>(data), size);

    std::size_t pos = 0;
    while (pos <= input.size()) {
        std::size_t end = input.find('\n', pos);
        if (end == std::string_view::npos) {
            end = input.size();
        }
        std::string_view record = input.substr(pos, end - pos);
        std::vector<Field> fields = split_fields(record);

        for (std::size_t i = 0; i < fields.size(); ++i) {
            const Field& field = fields[i];
            if (field.key == "LEN" && i + 1 < fields.size()) {
                std::size_t requested =
                    static_cast<std::size_t>(parse_number(field.value));
                std::string_view payload = fields[i + 1].value;
                std::uint8_t* scratch = new std::uint8_t[16];
                std::size_t count = std::min(requested, payload.size());
                if (count > 0) {
                    std::memcpy(scratch, payload.data(), count);
                }
                for (std::size_t k = 0; k < 16; ++k) {
                    checksum += scratch[k];
                }
                delete[] scratch;
            } else if (field.key == "IDX") {
                std::size_t index =
                    static_cast<std::size_t>(parse_number(field.value));
                const std::uint8_t table[8] = {1, 2, 3, 5, 8, 13, 21, 34};
                checksum += table[index];
            } else {
                for (char c : field.value) {
                    checksum += static_cast<std::uint8_t>(c);
                }
            }
        }

        if (end == input.size()) {
            break;
        }
        pos = end + 1;
    }
    return checksum;
}

} // namespace lab
