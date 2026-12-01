#include "fwaudit/error.hpp"
#include "fwaudit/json.hpp"
#include "fwaudit/publisher.hpp"
#include "fwaudit/report.hpp"
#include "fwaudit/sha256.hpp"

#include <chrono>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>

namespace fs = std::filesystem;

namespace {

int failures = 0;

void check(bool condition, const std::string& message) {
    if (!condition) {
        std::cerr << "FAIL: " << message << "\n";
        ++failures;
    }
}

template <typename Function>
void check_throws(Function&& function, const std::string& message) {
    try {
        function();
        check(false, message + " (no exception)");
    } catch (const fwaudit::Error&) {
    }
}

class TempDirectory {
public:
    TempDirectory() {
        const auto ticks = std::chrono::steady_clock::now()
                               .time_since_epoch().count();
        path_ = fs::temp_directory_path() /
                ("fwaudit-unit-" + std::to_string(ticks));
        fs::create_directories(path_);
    }

    ~TempDirectory() {
        std::error_code error;
        for (const auto& entry : fs::recursive_directory_iterator(
                 path_, fs::directory_options::skip_permission_denied, error)) {
            if (error) break;
            std::error_code ignored;
            fs::permissions(entry.path(), fs::perms::owner_all,
                            fs::perm_options::add, ignored);
        }
        fs::remove_all(path_, error);
    }

    const fs::path& path() const { return path_; }

private:
    fs::path path_;
};

void write_file(const fs::path& path, const std::string& contents) {
    fs::create_directories(path.parent_path());
    std::ofstream output(path, std::ios::binary);
    output << contents;
    if (!output) {
        throw std::runtime_error("failed to write test file");
    }
}

void test_sha256() {
    check(fwaudit::Sha256::hex("") ==
              "e3b0c44298fc1c149afbf4c8996fb924"
              "27ae41e4649b934ca495991b7852b855",
          "SHA-256 empty vector");
    check(fwaudit::Sha256::hex("abc") ==
              "ba7816bf8f01cfea414140de5dae2223"
              "b00361a396177a9cb410ff61f20015ad",
          "SHA-256 abc vector");
    check(fwaudit::Sha256::hex(
              "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq") ==
              "248d6a61d20638b8e5c026930c3e6039"
              "a33ce45964ff2167f6ecedd419db06c1",
          "SHA-256 long vector");
}

void test_json() {
    const auto value = fwaudit::Json::parse(
        R"({"name":"A\u00df","items":[1,true,null],"nested":{"value":2.5}})");
    check(value.at("name").as_string() == "A\xc3\x9f", "JSON unicode escape");
    check(value.at("items").as_array().size() == 3, "JSON array size");
    check(value.at("nested").at("value").as_number() == 2.5, "JSON number");
    const auto reparsed = fwaudit::Json::parse(value.canonical_dump());
    check(reparsed.canonical_dump() == value.canonical_dump(),
          "JSON canonical round trip");
    check_throws([] {
        (void)fwaudit::Json::parse(R"({"a":1,"a":2})");
    }, "duplicate JSON key rejected");
    check_throws([] {
        (void)fwaudit::Json::parse(R"({"a":})");
    }, "malformed JSON rejected");
}

void test_publish_and_freeze() {
    TempDirectory temp;
    const fs::path image = temp.path() / "image";
    const fs::path store = temp.path() / "store";
    write_file(image / "etc/os-release",
               "ID=unit\nVERSION_ID=\"1.2\"\nPRETTY_NAME=\"Unit\"\n");
    write_file(image / "boot/vmlinuz-unit", "kernel");
    write_file(image / "usr/bin/helper", "#!/bin/sh\n");
    fs::permissions(image / "usr/bin/helper",
                    fs::perms::owner_all | fs::perms::group_read |
                        fs::perms::others_read | fs::perms::set_uid,
                    fs::perm_options::replace);

    fwaudit::PublishRequest request;
    request.image = image;
    request.store = store;
    request.report_id = "unit-device";
    request.auditor = "unit-test";

    const auto first = fwaudit::publish_report(request);
    check(first.version == 1, "first publication is v1");
    check(first.directory.filename() == "v0001", "version directory name");
    check(fs::exists(first.directory / "report.json"), "report exists");
    check(fs::exists(first.directory / "report.md"), "markdown exists");
    check(fs::exists(first.directory / "publication.json"),
          "publication metadata exists");

    const auto report = fwaudit::read_report(first.directory);
    check(report.at("frozen").as_bool(), "report is frozen");
    check(report.at("conclusion").as_string() == "needs_review",
          "setuid finding requires review");
    check(!report.at("high_risk_permissions").as_array().empty(),
          "high-risk permissions are recorded");
    check(!report.at("boot_chain").as_array().empty(),
          "boot chain is recorded");
    check(report.at("unresolved_unknowns").as_array().empty(),
          "clean image has no unresolved unknowns");

    const auto old_mode = fs::status(first.directory / "report.json").permissions();
    check((old_mode & fs::perms::owner_write) == fs::perms::none,
          "published report is read-only");

    request.conclusion = "approved";
    request.rationale = "Device team accepted the documented risk";
    const auto second = fwaudit::publish_report(request);
    check(second.version == 2, "re-audit receives v2");
    check(second.directory.filename() == "v0002", "second version directory");
    check(first.report_sha256 != second.report_sha256,
          "new version has distinct report hash");
    const auto publication = fwaudit::read_report(second.directory);
    check(publication.at("previous").is_object(), "v2 records predecessor");
    check(publication.at("conclusion").as_string() == "approved",
          "v2 carries the new conclusion");
    check(fwaudit::read_report(first.directory).at("conclusion").as_string() ==
              "needs_review",
          "v1 conclusion remains frozen");

    std::vector<std::string> errors;
    check(fwaudit::verify_store(store, errors), "fresh store verifies");
    check(errors.empty(), "fresh store has no verification errors");

    fs::permissions(first.directory / "report.json", fs::perms::owner_all,
                    fs::perm_options::replace);
    {
        std::ofstream tamper(first.directory / "report.json", std::ios::app);
        tamper << " ";
    }
    check(!fwaudit::verify_store(store, errors), "tampered report fails verify");
    check(!errors.empty(), "tamper produces verification errors");
}

} // namespace

int main() {
    test_sha256();
    test_json();
    test_publish_and_freeze();
    if (failures != 0) {
        std::cerr << failures << " test(s) failed\n";
        return 1;
    }
    std::cout << "all unit tests passed\n";
    return 0;
}
