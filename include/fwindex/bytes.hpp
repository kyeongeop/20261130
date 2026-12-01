#pragma once

#include <cstddef>
#include <cstdint>
#include <filesystem>
#include <fstream>
#include <memory>
#include <span>
#include <string>
#include <vector>

namespace fwindex {

class ByteSource {
public:
    virtual ~ByteSource() = default;
    [[nodiscard]] virtual std::uint64_t size() const = 0;
    [[nodiscard]] virtual std::size_t read(std::uint64_t offset, std::span<std::byte> out) const = 0;

    [[nodiscard]] bool read_exact(std::uint64_t offset, std::span<std::byte> out) const {
        return read(offset, out) == out.size();
    }

    [[nodiscard]] std::vector<std::byte> slice(std::uint64_t offset, std::uint64_t length) const;
};

class MemoryByteSource final : public ByteSource {
public:
    explicit MemoryByteSource(std::vector<std::byte> bytes);

    [[nodiscard]] std::uint64_t size() const override;
    [[nodiscard]] std::size_t read(std::uint64_t offset, std::span<std::byte> out) const override;
    [[nodiscard]] std::span<const std::byte> bytes() const;

private:
    std::vector<std::byte> bytes_;
};

class FileByteSource final : public ByteSource {
public:
    explicit FileByteSource(const std::filesystem::path& path);

    [[nodiscard]] std::uint64_t size() const override;
    [[nodiscard]] std::size_t read(std::uint64_t offset, std::span<std::byte> out) const override;
    [[nodiscard]] const std::filesystem::path& path() const;

private:
    std::filesystem::path path_;
    mutable std::ifstream stream_;
    std::uint64_t size_ = 0;
};

} // namespace fwindex
