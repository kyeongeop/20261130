#include "fwindex/bytes.hpp"
#include "fwindex/formats.hpp"
#include "fwindex/indexer.hpp"
#include "fwindex/json.hpp"

#include <algorithm>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <iostream>
#include <span>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

namespace {

using Bytes = std::vector<std::byte>;

[[nodiscard]] Bytes bytes_from(std::string_view text) {
    Bytes result(text.size());
    std::memcpy(result.data(), text.data(), text.size());
    return result;
}

void require(bool condition, std::string_view message) {
    if (!condition) {
        throw std::runtime_error(std::string(message));
    }
}

void put_octal(Bytes& header, std::size_t offset, std::size_t width, std::uint64_t value) {
    std::string digits(width, '0');
    for (std::size_t index = width; index > 0 && value != 0; --index) {
        digits[index - 1] = static_cast<char>('0' + (value & 7));
        value >>= 3U;
    }
    for (std::size_t index = 0; index < width; ++index) {
        header[offset + index] = static_cast<std::byte>(digits[index]);
    }
}

[[nodiscard]] Bytes make_tar(
    std::string_view name,
    const Bytes& data,
    char type = '0') {
    Bytes archive(512, std::byte{0});
    require(name.size() < 100, "test tar name too long");
    std::memcpy(archive.data(), name.data(), name.size());
    put_octal(archive, 100, 8, 0644);
    put_octal(archive, 108, 8, 0);
    put_octal(archive, 116, 8, 0);
    put_octal(archive, 124, 12, type == '0' ? data.size() : 0);
    put_octal(archive, 136, 12, 0);
    std::fill(archive.begin() + 148, archive.begin() + 156, std::byte{' '});
    archive[156] = static_cast<std::byte>(type);
    std::memcpy(archive.data() + 257, "ustar", 5);
    std::memcpy(archive.data() + 263, "00", 2);

    std::uint64_t checksum = 0;
    for (const auto value : archive) {
        checksum += std::to_integer<std::uint8_t>(value);
    }
    put_octal(archive, 148, 6, checksum);
    archive[154] = std::byte{0};
    archive[155] = std::byte{' '};

    if (type == '0') {
        archive.insert(archive.end(), data.begin(), data.end());
        const auto remainder = archive.size() % 512;
        if (remainder != 0) {
            archive.resize(archive.size() + (512 - remainder), std::byte{0});
        }
    }
    archive.resize(archive.size() + 1024, std::byte{0});
    return archive;
}

void put_le16(Bytes& bytes, std::size_t offset, std::uint16_t value) {
    bytes[offset] = static_cast<std::byte>(value & 0xFF);
    bytes[offset + 1] = static_cast<std::byte>((value >> 8U) & 0xFF);
}

void put_le32(Bytes& bytes, std::size_t offset, std::uint32_t value) {
    for (std::size_t index = 0; index < 4; ++index) {
        bytes[offset + index] = static_cast<std::byte>((value >> (index * 8U)) & 0xFF);
    }
}

[[nodiscard]] std::uint32_t crc32(std::span<const std::byte> bytes) {
    std::uint32_t crc = 0xFFFFFFFFU;
    for (const auto value : bytes) {
        crc ^= std::to_integer<std::uint8_t>(value);
        for (int bit = 0; bit < 8; ++bit) {
            crc = (crc >> 1U) ^ (0xEDB88320U & (0U - (crc & 1U)));
        }
    }
    return ~crc;
}

[[nodiscard]] Bytes make_zip(std::string_view name, const Bytes& data) {
    Bytes zip(30, std::byte{0});
    put_le32(zip, 0, 0x04034B50U);
    put_le16(zip, 4, 20);
    put_le32(zip, 14, crc32(data));
    put_le32(zip, 18, static_cast<std::uint32_t>(data.size()));
    put_le32(zip, 22, static_cast<std::uint32_t>(data.size()));
    put_le16(zip, 26, static_cast<std::uint16_t>(name.size()));
    zip.insert(zip.end(), reinterpret_cast<const std::byte*>(name.data()),
               reinterpret_cast<const std::byte*>(name.data() + name.size()));
    zip.insert(zip.end(), data.begin(), data.end());

    const auto central_offset = zip.size();
    Bytes central(46, std::byte{0});
    put_le32(central, 0, 0x02014B50U);
    put_le16(central, 4, 20);
    put_le16(central, 6, 20);
    put_le32(central, 16, crc32(data));
    put_le32(central, 20, static_cast<std::uint32_t>(data.size()));
    put_le32(central, 24, static_cast<std::uint32_t>(data.size()));
    put_le16(central, 28, static_cast<std::uint16_t>(name.size()));
    central.insert(central.end(), reinterpret_cast<const std::byte*>(name.data()),
                   reinterpret_cast<const std::byte*>(name.data() + name.size()));
    zip.insert(zip.end(), central.begin(), central.end());

    Bytes end(22, std::byte{0});
    put_le32(end, 0, 0x06054B50U);
    put_le16(end, 8, 1);
    put_le16(end, 10, 1);
    put_le32(end, 12, static_cast<std::uint32_t>(central.size()));
    put_le32(end, 16, static_cast<std::uint32_t>(central_offset));
    zip.insert(zip.end(), end.begin(), end.end());
    return zip;
}

[[nodiscard]] const fwindex::IndexLayer* find_layer(
    const fwindex::IndexDocument& document,
    std::string_view path) {
    const auto found = std::find_if(document.layers.begin(), document.layers.end(), [&](const auto& layer) {
        return layer.path == path;
    });
    return found == document.layers.end() ? nullptr : &*found;
}

[[nodiscard]] const fwindex::IndexEntry* find_entry(
    const fwindex::IndexDocument& document,
    std::string_view path) {
    const auto found = std::find_if(document.entries.begin(), document.entries.end(), [&](const auto& entry) {
        return entry.path == path;
    });
    return found == document.entries.end() ? nullptr : &*found;
}

void test_signature_detection() {
    Bytes gzip{std::byte{0x1F}, std::byte{0x8B}, std::byte{0x08}, std::byte{0x00}};
    const auto detected_gzip = fwindex::detect_signature(gzip);
    require(detected_gzip.has_value(), "gzip signature not detected");
    require(detected_gzip->name == "gzip", "wrong gzip name");
    require(detected_gzip->category == fwindex::FormatCategory::Compression, "wrong gzip category");

    Bytes ext(2048, std::byte{0});
    const auto set32 = [&](std::size_t offset, std::uint32_t value) {
        for (std::size_t index = 0; index < 4; ++index) {
            ext[offset + index] = static_cast<std::byte>((value >> (index * 8)) & 0xFF);
        }
    };
    set32(1024, 16);
    set32(1028, 4);
    set32(1048, 1);
    set32(1024 + 0x60, 0x40);
    ext[1080] = std::byte{0x53};
    ext[1081] = std::byte{0xEF};
    const auto detected_ext = fwindex::detect_signature(ext);
    require(detected_ext.has_value(), "ext signature not detected");
    require(detected_ext->name == "ext4", "ext4 feature flags not recognized");
    require(detected_ext->has_size_hint, "ext size hint missing");
}

void test_concatenated_tar_segments() {
    const auto first = make_tar("etc/a.txt", bytes_from("alpha\n"));
    const auto second = make_tar("bin/b", bytes_from("beta\n"));
    Bytes image = first;
    image.insert(image.end(), second.begin(), second.end());

    fwindex::MemoryByteSource source(std::move(image));
    const auto document = fwindex::build_index(source, "concat.tar");
    require(document.summary.segments == 2, "expected two segments");
    require(document.summary.entries == 2, "expected two entries");
    require(document.summary.failed_layers == 0, "unexpected failed layer");
    require(document.layers[0].source.offset == 0, "first segment offset");
    require(document.layers[1].source.offset == first.size(), "second segment offset");
    require(document.layers[1].source.image_offset == first.size(), "second image offset");
    require(find_entry(document, "/etc/a.txt") != nullptr, "first path missing");
    require(find_entry(document, "/@0x00000800/bin/b") != nullptr, "second path missing");

    const auto json = fwindex::render_json(document, false);
    require(json.find("\"path_index\"") != std::string::npos, "path_index missing");
    require(json.find("\"/etc/a.txt\"") != std::string::npos, "indexed path missing");
}

void test_zip_central_directory_boundary() {
    const auto zip = make_zip("etc/zip.txt", bytes_from("zip\n"));
    Bytes image = zip;
    const auto trailing = make_tar("after.txt", bytes_from("after\n"));
    image.insert(image.end(), trailing.begin(), trailing.end());

    fwindex::MemoryByteSource source(std::move(image));
    const auto document = fwindex::build_index(source, "archive.zip.bin");
    require(document.summary.segments == 2, "zip central directory split into a segment");
    require(document.layers[0].format.name == "zip", "zip not recognized");
    require(document.layers[0].source.size == zip.size(), "zip EOCD boundary not used");
    require(document.layers[1].source.offset == zip.size(), "trailing segment offset");
    require(find_entry(document, "/etc/zip.txt") != nullptr, "zip member missing");
    const auto trailing_entry = std::find_if(
        document.entries.begin(),
        document.entries.end(),
        [&](const auto& entry) {
            return entry.member_path == "after.txt" &&
                   entry.layer_id == document.layers[1].id;
        });
    require(trailing_entry != document.entries.end(), "trailing member missing");
}

void test_corrupt_segment_isolation() {
    Bytes image(16, std::byte{0});
    image.push_back(std::byte{0x1F});
    image.push_back(std::byte{0x8B});
    image.push_back(std::byte{0x08});
    image.push_back(std::byte{0x00});
    image.resize(image.size() + 124, std::byte{0});
    const auto valid = make_tar("ok/file", bytes_from("safe\n"));
    image.insert(image.end(), valid.begin(), valid.end());

    fwindex::MemoryByteSource source(std::move(image));
    const auto document = fwindex::build_index(source, "corrupt.bin");
    require(document.summary.segments == 2, "expected corrupt and valid segments");
    require(document.summary.failed_layers == 1, "corrupt layer not isolated");
    require(document.layers[0].status == fwindex::LayerStatus::Failed, "corrupt layer status");
    require(document.layers[0].source.offset == 16, "corrupt layer offset");
    require(document.layers[1].status == fwindex::LayerStatus::Ok, "valid layer status");
    require(document.layers[1].source.offset == 144, "valid layer offset after corruption");
    require(find_entry(document, "/@0x00000090/ok/file") != nullptr, "valid entry missing");
}

void test_nested_archive_provenance() {
    const auto inner = make_tar("root.txt", bytes_from("nested\n"));
    const auto outer = make_tar("inner.tar", inner);
    fwindex::MemoryByteSource source(outer);
    const auto document = fwindex::build_index(source, "outer.tar");

    require(document.layers.size() == 2, "expected parent and child layers");
    const auto* child = find_layer(document, "/inner.tar");
    require(child != nullptr, "nested layer missing");
    require(child->parent_id == document.layers[0].id, "nested parent id");
    require(child->container_entry_id.has_value(), "container entry id missing");
    require(child->source.offset == 512, "nested source offset");
    require(child->source.anchor_offset == 0, "nested anchor offset");
    const auto* nested = find_entry(document, "/inner.tar/root.txt");
    require(nested != nullptr, "nested entry path missing");
    require(nested->source.provenance.size() == 3, "provenance chain length");
}

void test_nested_failure_does_not_hide_siblings() {
    Bytes broken_gzip{std::byte{0x1F}, std::byte{0x8B}, std::byte{0x08}, std::byte{0x00}};
    broken_gzip.resize(128, std::byte{0});
    const auto good_tar = make_tar("good.txt", bytes_from("good\n"));

    Bytes outer(512, std::byte{0});
    const auto first = make_tar("broken.gz", broken_gzip);
    const auto second = make_tar("good.tar", good_tar);
    outer.assign(first.begin(), first.end() - 1024);
    Bytes combined = outer;
    combined.insert(combined.end(), second.begin(), second.end());
    combined.insert(combined.end(), 1024, std::byte{0});

    fwindex::MemoryByteSource source(std::move(combined));
    const auto document = fwindex::build_index(source, "nested-corrupt.tar");
    require(document.layers.size() == 3, "expected outer and two child layers");
    require(document.summary.failed_layers == 1, "nested failure count");
    require(document.layers[0].status == fwindex::LayerStatus::Ok, "outer layer should stay ok");
    require(document.layers[1].status == fwindex::LayerStatus::Failed, "broken child status");
    require(document.layers[2].status == fwindex::LayerStatus::Ok, "good child status");
    require(find_entry(document, "/good.tar/good.txt") != nullptr, "sibling entry missing");
}

void test_filesystem_identification() {
    Bytes image(2048, std::byte{0});
    const auto set32 = [&](std::size_t offset, std::uint32_t value) {
        for (std::size_t index = 0; index < 4; ++index) {
            image[offset + index] = static_cast<std::byte>((value >> (index * 8)) & 0xFF);
        }
    };
    set32(1024, 16);
    set32(1028, 1);
    set32(1048, 0);
    image[1080] = std::byte{0x53};
    image[1081] = std::byte{0xEF};

    fwindex::MemoryByteSource source(std::move(image));
    const auto document = fwindex::build_index(source, "rootfs.ext2");
    require(document.layers.size() == 1, "filesystem layer missing");
    require(document.layers[0].format.name == "ext2", "ext2 not identified");
    require(document.layers[0].format.category == fwindex::FormatCategory::Filesystem, "wrong fs category");
    require(document.layers[0].status == fwindex::LayerStatus::Identified, "filesystem layer status");
}

} // namespace

int main() {
    try {
        test_signature_detection();
        test_concatenated_tar_segments();
        test_zip_central_directory_boundary();
        test_corrupt_segment_isolation();
        test_nested_archive_provenance();
        test_nested_failure_does_not_hide_siblings();
        test_filesystem_identification();
        std::cout << "all fwindex tests passed\n";
        return 0;
    } catch (const std::exception& error) {
        std::cerr << "fwindex test failure: " << error.what() << '\n';
        return 1;
    }
}
