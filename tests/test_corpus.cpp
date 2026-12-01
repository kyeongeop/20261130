#include "fuzzlab/corpus_store.hpp"
#include "fuzzlab/sha256.hpp"
#include "fuzzlab/time_utils.hpp"

#include <chrono>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>

namespace {

class TestFailure : public std::runtime_error {
public:
    using std::runtime_error::runtime_error;
};

#define CHECK(condition)                                                     \
    do {                                                                     \
        if (!(condition)) {                                                  \
            throw TestFailure(std::string("check failed at line ") +         \
                              std::to_string(__LINE__) + ": " #condition);  \
        }                                                                    \
    } while (false)

class TemporaryDirectory {
public:
    TemporaryDirectory() {
        const auto suffix =
            std::chrono::steady_clock::now().time_since_epoch().count();
        path_ = std::filesystem::temp_directory_path() /
                ("fuzzlab-test-" + std::to_string(suffix));
        std::filesystem::create_directories(path_);
    }

    ~TemporaryDirectory() {
        std::error_code error;
        std::filesystem::remove_all(path_, error);
    }

    TemporaryDirectory(const TemporaryDirectory&) = delete;
    TemporaryDirectory& operator=(const TemporaryDirectory&) = delete;

    [[nodiscard]] const std::filesystem::path& path() const {
        return path_;
    }

private:
    std::filesystem::path path_;
};

void write_file(const std::filesystem::path& path, std::string_view content) {
    std::filesystem::create_directories(path.parent_path());
    std::ofstream output(path, std::ios::binary | std::ios::trunc);
    if (!output) {
        throw TestFailure("cannot create test file " + path.string());
    }
    output.write(content.data(),
                 static_cast<std::streamsize>(content.size()));
    if (!output) {
        throw TestFailure("cannot write test file " + path.string());
    }
}

void test_sha256_vectors() {
    CHECK(fuzzlab::sha256_hex(std::span<const std::uint8_t>{}) ==
          "e3b0c44298fc1c149afbf4c8996fb924"
          "27ae41e4649b934ca495991b7852b855");
    const std::string abc = "abc";
    CHECK(fuzzlab::sha256_hex(std::span<const std::uint8_t>(
              reinterpret_cast<const std::uint8_t*>(abc.data()),
              abc.size())) ==
          "ba7816bf8f01cfea414140de5dae2223"
          "b00361a396177a9cb410ff61f20015ad");

    fuzzlab::Sha256 incremental;
    incremental.update(std::string_view("a"));
    incremental.update(std::string_view("b"));
    incremental.update(std::string_view("c"));
    CHECK(fuzzlab::to_hex(incremental.finish()) ==
          "ba7816bf8f01cfea414140de5dae2223"
          "b00361a396177a9cb410ff61f20015ad");
}

void test_import_dedup_and_provenance() {
    TemporaryDirectory temporary;
    const auto store_path = temporary.path() / "store";
    const auto source_directory = temporary.path() / "seeds";
    const auto original = source_directory / "original.bin";
    write_file(original, "same corpus bytes");

    fuzzlab::CorpusStore store(store_path);
    store.initialize();
    const auto first = store.import({source_directory});
    CHECK(first.files_scanned == 1);
    CHECK(first.new_samples == 1);
    CHECK(first.duplicate_files == 0);
    CHECK(first.errors.empty());

    auto samples = store.samples();
    CHECK(samples.size() == 1);
    const std::string id = samples.front().digest;
    const std::string expected =
        fuzzlab::sha256_hex(std::span<const std::uint8_t>(
            reinterpret_cast<const std::uint8_t*>("same corpus bytes"),
            std::string_view("same corpus bytes").size()));
    CHECK(id == expected);
    const auto first_seen = samples.front().first_seen_ns;
    CHECK(samples.front().size == std::string_view("same corpus bytes").size());
    CHECK(samples.front().paths.size() == 1);
    CHECK(samples.front().paths.front().path ==
          std::filesystem::absolute(original).lexically_normal().string());

    const auto moved = source_directory / "renamed-and-moved.bin";
    std::filesystem::rename(original, moved);
    const auto second = store.import({moved});
    CHECK(second.new_samples == 0);
    CHECK(second.duplicate_files == 1);
    CHECK(second.errors.empty());

    samples = store.samples();
    CHECK(samples.size() == 1);
    CHECK(samples.front().digest == id);
    CHECK(samples.front().first_seen_ns == first_seen);
    CHECK(samples.front().paths.size() == 2);
    CHECK(samples.front().paths.front().path ==
          std::filesystem::absolute(source_directory / "original.bin")
              .lexically_normal()
              .string());

    fuzzlab::CorpusStore reloaded(store_path);
    const auto persisted = reloaded.find(id.substr(0, 12));
    CHECK(persisted.has_value());
    CHECK(persisted->digest == id);
    CHECK(persisted->first_seen_ns == first_seen);
    CHECK(persisted->paths.size() == 2);
    CHECK(std::filesystem::exists(reloaded.object_path(id)));

    const auto verified = reloaded.verify();
    CHECK(verified.checked == 1);
    CHECK(verified.missing == 0);
    CHECK(verified.corrupt == 0);
}

void test_tags_and_filters() {
    TemporaryDirectory temporary;
    fuzzlab::CorpusStore store(temporary.path() / "store");
    write_file(temporary.path() / "one", "one");
    write_file(temporary.path() / "two", "two");
    const auto imported = store.import(
        {temporary.path() / "one", temporary.path() / "two"},
        fuzzlab::ImportOptions{{"seed"}});
    CHECK(imported.new_samples == 2);
    CHECK(imported.errors.empty());

    auto samples = store.samples();
    CHECK(samples.size() == 2);
    const std::string first_id = samples[0].digest;
    const std::string second_id = samples[1].digest;
    CHECK(samples[0].tags == std::vector<std::string>{"seed"});

    auto updated = store.add_tags(first_id, {"crash", "asan"});
    CHECK(updated.tags ==
          (std::vector<std::string>{"asan", "crash", "seed"}));
    updated = store.remove_tags(first_id, {"seed"});
    CHECK(updated.tags == (std::vector<std::string>{"asan", "crash"}));
    updated = store.set_tags(first_id, {"regression", "crash", "crash"});
    CHECK(updated.tags == (std::vector<std::string>{"crash", "regression"}));
    store.add_tags(second_id, {"seed"});

    CHECK(store.samples_with_tags({"crash"}).size() == 1);
    CHECK(store.samples_with_tags({"seed"}).size() == 1);
    CHECK(store.samples_with_tags({"seed", "crash"}).empty());

    fuzzlab::CorpusStore reloaded(temporary.path() / "store");
    const auto persisted = reloaded.find(first_id.substr(0, 8));
    CHECK(persisted.has_value());
    CHECK(persisted->tags ==
          (std::vector<std::string>{"crash", "regression"}));

    bool ambiguous = false;
    try {
        (void)reloaded.resolve("");
    } catch (const std::invalid_argument&) {
        ambiguous = true;
    }
    CHECK(ambiguous);
}

void test_import_is_stable_for_duplicate_batch_entries() {
    TemporaryDirectory temporary;
    const auto first_path = temporary.path() / "a" / "one";
    const auto second_path = temporary.path() / "b" / "two";
    write_file(first_path, "duplicate");
    write_file(second_path, "duplicate");

    fuzzlab::CorpusStore store(temporary.path() / "store");
    const auto result =
        store.import({temporary.path() / "a", temporary.path() / "b"});
    CHECK(result.files_scanned == 2);
    CHECK(result.new_samples == 1);
    CHECK(result.duplicate_files == 1);
    CHECK(result.files.size() == 2);
    CHECK(result.files[0].digest == result.files[1].digest);
    CHECK(store.samples().size() == 1);
}

void test_verify_detects_missing_and_corrupt_objects() {
    TemporaryDirectory temporary;
    fuzzlab::CorpusStore store(temporary.path() / "store");
    const auto source = temporary.path() / "source";
    write_file(source, "original");
    const auto result = store.import({source});
    CHECK(result.new_samples == 1);

    const std::string digest = store.samples().front().digest;
    const auto object = store.object_path(digest);
    write_file(object, "tampered");
    const auto corrupt = store.verify();
    CHECK(corrupt.checked == 1);
    CHECK(corrupt.corrupt == 1);
    CHECK(corrupt.missing == 0);

    std::filesystem::remove(object);
    const auto missing = store.verify();
    CHECK(missing.checked == 1);
    CHECK(missing.corrupt == 0);
    CHECK(missing.missing == 1);
}

}  // namespace

int main() {
    try {
        test_sha256_vectors();
        test_import_dedup_and_provenance();
        test_tags_and_filters();
        test_import_is_stable_for_duplicate_batch_entries();
        test_verify_detects_missing_and_corrupt_objects();
    } catch (const std::exception& error) {
        std::cerr << "FAIL: " << error.what() << '\n';
        return 1;
    }
    std::cout << "All corpus manager tests passed.\n";
    return 0;
}
