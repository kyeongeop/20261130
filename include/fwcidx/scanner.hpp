#pragma once

#include <string>

#include "fwcidx/archive_reader.hpp"
#include "fwcidx/detector.hpp"
#include "fwcidx/types.hpp"

namespace fwcidx {

struct ScanOptions {
    DetectorConfig detector;
    ArchiveOptions archive;
    // When false the report only carries masked values (the default).
    bool revealValues = false;
};

class CredentialScanner {
public:
    explicit CredentialScanner(ScanOptions options = {});

    // Scan a file, a directory tree or an archive path.
    CredentialIndex scan(const std::string& inputPath) const;

private:
    void processFile(const std::string& physicalPath,
                     const std::string& logicalPath,
                     std::vector<CredentialFinding>& findings,
                     ScanSummary& summary) const;

    void processContent(const std::string& logicalPath,
                        const std::string& content, bool binary,
                        std::vector<CredentialFinding>& findings) const;

    ScanOptions options_;
};

// Merge findings with equal normalized values, preserving every source
// location, and convert them into scored index entries.
CredentialIndex buildIndex(std::vector<CredentialFinding> findings,
                           bool revealValues, ScanSummary summary);

} // namespace fwcidx
