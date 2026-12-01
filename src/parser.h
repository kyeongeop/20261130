#pragma once

#include <cstddef>
#include <cstdint>

namespace lab {

// Parses a line/field based record format:
//   record := field ('|' field)*
//   lines  := record ('\n' record)*
//   field  := key '=' value
//
// LEN=n copies min(n, next-value-size) bytes from the next field into a
// 16-byte heap buffer. Values larger than 16 intentionally trigger ASan.
// IDX=n indexes an 8-entry table. Indexes of 8 or more intentionally trigger
// UBSan. The returned checksum keeps the parser work observable.
int run_parser(const std::uint8_t* data, std::size_t size);

} // namespace lab
