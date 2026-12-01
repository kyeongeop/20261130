#include "fwperm/types.hpp"

#include <array>
#include <sys/stat.h>

namespace fwperm {

FileType fileTypeFromMode(unsigned int mode) {
    switch (mode & S_IFMT) {
        case S_IFREG: return FileType::Regular;
        case S_IFDIR: return FileType::Directory;
        case S_IFLNK: return FileType::Symlink;
        case S_IFBLK: return FileType::BlockDevice;
        case S_IFCHR: return FileType::CharDevice;
        case S_IFIFO: return FileType::Fifo;
        case S_IFSOCK: return FileType::Socket;
        default: return FileType::Other;
    }
}

std::string fileTypeName(FileType type) {
    switch (type) {
        case FileType::Regular: return "file";
        case FileType::Directory: return "dir";
        case FileType::Symlink: return "symlink";
        case FileType::BlockDevice: return "block";
        case FileType::CharDevice: return "char";
        case FileType::Fifo: return "fifo";
        case FileType::Socket: return "socket";
        default: return "other";
    }
}

static char typeChar(FileType type) {
    switch (type) {
        case FileType::Directory: return 'd';
        case FileType::Symlink: return 'l';
        case FileType::BlockDevice: return 'b';
        case FileType::CharDevice: return 'c';
        case FileType::Fifo: return 'p';
        case FileType::Socket: return 's';
        default: return '-';
    }
}

std::string modeString(uint16_t mode, FileType type) {
    std::string out;
    out.resize(10);
    out[0] = typeChar(type);
    static constexpr std::array<int, 9> bits = {
        0400, 0200, 0100, 0040, 0020, 0010, 0004, 0002, 0001};
    for (size_t i = 0; i < bits.size(); ++i) {
        static constexpr std::array<char, 3> rwx_char = {'r', 'w', 'x'};
        const size_t slot = i % 3;
        if (slot < 2) {
            out[i + 1] = (mode & bits[i]) ? rwx_char[slot] : '-';
        } else {
            const bool execute = mode & bits[i];
            const int position = static_cast<int>(i / 3);
            if (position == 0 && (mode & kSetuid)) {
                out[i + 1] = execute ? 's' : 'S';
            } else if (position == 1 && (mode & kSetgid)) {
                out[i + 1] = execute ? 's' : 'S';
            } else if (position == 2 && (mode & kSticky)) {
                out[i + 1] = execute ? 't' : 'T';
            } else {
                out[i + 1] = execute ? 'x' : '-';
            }
        }
    }
    return out;
}

std::string specialBitsString(uint16_t mode) {
    std::string out;
    if (mode & kSetuid) out += "setuid";
    if (mode & kSetgid) {
        if (!out.empty()) out += ',';
        out += "setgid";
    }
    if (mode & kSticky) {
        if (!out.empty()) out += ',';
        out += "sticky";
    }
    if (out.empty()) out = "-";
    return out;
}

}  // namespace fwperm
