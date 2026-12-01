#pragma once

#include <cstdint>
#include <filesystem>
#include <optional>
#include <string>
#include <string_view>
#include <vector>

namespace fuzzlab {

struct ObservedPath {
    std::string path;
    std::int64_t first_seen_ns = 0;
    std::int64_t last_seen_ns = 0;
};

struct Sample {
    std::string digest;
    std::uint64_t size = 0;
    std::int64_t first_seen_ns = 0;
    std::int64_t last_seen_ns = 0;
    std::vector<std::string> tags;
    std::vector<ObservedPath> paths;
};

struct ImportOptions {
    std::vector<std::string> tags;
};

struct ImportedFile {
    std::string source;
    std::string digest;
    bool duplicate = false;
};

struct ImportResult {
    std::size_t files_scanned = 0;
    std::size_t new_samples = 0;
    std::size_t duplicate_files = 0;
    std::vector<std::string> new_ids;
    std::vector<std::string> duplicate_ids;
    std::vector<ImportedFile> files;
    std::vector<std::string> errors;
};

struct VerifyResult {
    std::size_t checked = 0;
    std::size_t missing = 0;
    std::size_t corrupt = 0;
    std::vector<std::string> errors;
};

class CorpusStore {
public:
    explicit CorpusStore(std::filesystem::path root);

    [[nodiscard]] const std::filesystem::path& root() const noexcept;
    [[nodiscard]] std::filesystem::path manifest_path() const;
    [[nodiscard]] std::filesystem::path object_path(std::string_view digest) const;

    void initialize();

    [[nodiscard]] std::vector<Sample> samples() const;
    [[nodiscard]] std::vector<Sample> samples_with_tags(
        const std::vector<std::string>& tags) const;
    [[nodiscard]] std::optional<Sample> find(std::string_view selector) const;
    [[nodiscard]] std::string resolve(std::string_view selector) const;

    ImportResult import(const std::vector<std::filesystem::path>& inputs,
                        const ImportOptions& options = {});

    Sample add_tags(std::string_view selector,
                    const std::vector<std::string>& tags);
    Sample remove_tags(std::string_view selector,
                       const std::vector<std::string>& tags);
    Sample set_tags(std::string_view selector,
                    const std::vector<std::string>& tags);

    [[nodiscard]] VerifyResult verify() const;

private:
    void ensure_loaded() const;
    void load() const;
    void save() const;

    std::filesystem::path root_;
    mutable bool loaded_ = false;
    mutable std::vector<Sample> samples_;
};

[[nodiscard]] std::string normalize_tag(std::string_view tag);

}  // namespace fuzzlab
