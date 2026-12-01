#include "fwindex/bytes.hpp"

#include <algorithm>
#include <stdexcept>

namespace fwindex {

std::vector<std::byte> ByteSource::slice(std::uint64_t offset, std::uint64_t length) const {
    if (offset >= size()) {
        return {};
    }
    const auto bounded = std::min<std::uint64_t>(length, size() - offset);
    std::vector<std::byte> result(static_cast<std::size_t>(bounded));
    const auto got = read(offset, result);
    result.resize(got);
    return result;
}

MemoryByteSource::MemoryByteSource(std::vector<std::byte> bytes) : bytes_(std::move(bytes)) {}

std::uint64_t MemoryByteSource::size() const {
    return bytes_.size();
}

std::size_t MemoryByteSource::read(std::uint64_t offset, std::span<std::byte> out) const {
    if (offset >= bytes_.size()) {
        return 0;
    }
    const auto available = bytes_.size() - static_cast<std::size_t>(offset);
    const auto count = std::min(out.size(), available);
    std::copy_n(bytes_.begin() + static_cast<std::ptrdiff_t>(offset), count, out.begin());
    return count;
}

std::span<const std::byte> MemoryByteSource::bytes() const {
    return bytes_;
}

FileByteSource::FileByteSource(const std::filesystem::path& path)
    : path_(path),
      stream_(path, std::ios::binary) {
    if (!stream_) {
        throw std::runtime_error("cannot open image: " + path.string());
    }
    stream_.seekg(0, std::ios::end);
    const auto end = stream_.tellg();
    if (end < 0) {
        throw std::runtime_error("cannot determine image size: " + path.string());
    }
    size_ = static_cast<std::uint64_t>(end);
}

std::uint64_t FileByteSource::size() const {
    return size_;
}

std::size_t FileByteSource::read(std::uint64_t offset, std::span<std::byte> out) const {
    if (offset >= size_ || out.empty()) {
        return 0;
    }
    const auto count = static_cast<std::size_t>(
        std::min<std::uint64_t>(out.size(), size_ - offset));
    stream_.clear();
    stream_.seekg(static_cast<std::streamoff>(offset), std::ios::beg);
    if (!stream_) {
        return 0;
    }
    stream_.read(reinterpret_cast<char*>(out.data()), static_cast<std::streamsize>(count));
    return static_cast<std::size_t>(stream_.gcount());
}

const std::filesystem::path& FileByteSource::path() const {
    return path_;
}

} // namespace fwindex
