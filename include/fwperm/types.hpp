#pragma once

#include <cstdint>
#include <string>

namespace fwperm {

enum class FileType : uint8_t {
    Regular = 0,
    Directory,
    Symlink,
    BlockDevice,
    CharDevice,
    Fifo,
    Socket,
    Other,
};

std::string fileTypeName(FileType type);
FileType fileTypeFromMode(unsigned int mode);

struct FileEntry {
    uint64_t id = 0;
    std::string path;
    std::string link_target;
    FileType type = FileType::Other;
    uint16_t mode = 0;
    uint32_t uid = 0;
    uint32_t gid = 0;
    std::string owner;
    std::string group;
    uint64_t size = 0;
    int64_t mtime = 0;
    std::string layer;
    std::string source;
    int depth = 0;
    int64_t header_offset = -1;
    int64_t data_offset = -1;
    std::string archive_format;
    bool raw_offset_valid = false;
};

constexpr uint16_t kSetuid = 04000;
constexpr uint16_t kSetgid = 02000;
constexpr uint16_t kSticky = 01000;
constexpr uint16_t kPermMask = 07777;

std::string modeString(uint16_t mode, FileType type);
std::string specialBitsString(uint16_t mode);

}  // namespace fwperm
