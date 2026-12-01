#include "fwcidx/scanner.hpp"

#include <algorithm>
#include <filesystem>
#include <fstream>
#include <map>
#include <sstream>

#include "fwcidx/masking.hpp"
#include "fwcidx/scoring.hpp"

namespace fwcidx {
namespace {

std::string readFile(const std::filesystem::path& path,
                     std::size_t maxBytes) {
    std::ifstream stream(path, std::ios::binary);
    if (!stream) {
        return {};
    }
    std::ostringstream buffer;
    buffer << stream.rdbuf();
    std::string content = buffer.str();
    if (content.size() > maxBytes) {
        content.resize(maxBytes);
    }
    return content;
}

} // namespace

CredentialScanner::CredentialScanner(ScanOptions options)
    : options_(options) {}

void CredentialScanner::processContent(
    const std::string& logicalPath, const std::string& content, bool binary,
    std::vector<CredentialFinding>& findings) const {
    CredentialDetector detector(options_.detector);
    if (binary) {
        auto binaryFindings = detector.scanBinary(logicalPath, content);
        findings.insert(findings.end(),
                        std::make_move_iterator(binaryFindings.begin()),
                        std::make_move_iterator(binaryFindings.end()));
        return;
    }
    auto textFindings = detector.scanText(logicalPath, content);
    findings.insert(findings.end(),
                    std::make_move_iterator(textFindings.begin()),
                    std::make_move_iterator(textFindings.end()));
}

void CredentialScanner::processFile(
    const std::string& physicalPath, const std::string& logicalPath,
    std::vector<CredentialFinding>& findings, ScanSummary& summary) const {
    std::error_code error;
    if (!std::filesystem::is_regular_file(physicalPath, error) || error) {
        return;
    }
    const auto size = std::filesystem::file_size(physicalPath, error);
    if (error || size > options_.detector.maxFileBytes) {
        return;
    }
    const std::string content =
        readFile(physicalPath, options_.detector.maxFileBytes);
    if (content.empty()) {
        ++summary.filesScanned;
        return;
    }
    ++summary.filesScanned;

    if (isArchive(content)) {
        ArchiveOptions archiveOptions = options_.archive;
        archiveOptions.onArchiveOpened =
            [&summary](const std::string&) { ++summary.archivesOpened; };
        walkArchive(
            content, logicalPath, archiveOptions,
            [&](const ExtractedFile& member) {
                ++summary.filesScanned;
                processContent(member.logicalPath, member.content,
                               member.binary, findings);
            });
        return;
    }

    bool binary = false;
    const std::size_t sample = std::min(content.size(), std::size_t(4096));
    for (std::size_t i = 0; i < sample; ++i) {
        if (content[i] == '\0') {
            binary = true;
            break;
        }
    }
    processContent(logicalPath, content, binary, findings);
}

CredentialIndex CredentialScanner::scan(const std::string& inputPath) const {
    std::vector<CredentialFinding> findings;
    ScanSummary summary;

    std::error_code error;
    if (std::filesystem::is_directory(inputPath, error) && !error) {
        for (const auto& entry :
             std::filesystem::recursive_directory_iterator(
                 inputPath,
                 std::filesystem::directory_options::skip_permission_denied,
                 error)) {
            if (error) {
                error.clear();
                continue;
            }
            const std::string physical = entry.path().string();
            std::error_code relativeError;
            const std::string logical =
                std::filesystem::relative(physical, inputPath, relativeError)
                    .string();
            processFile(physical, logical, findings, summary);
        }
    } else {
        processFile(inputPath, std::filesystem::path(inputPath).filename().string(),
                    findings, summary);
    }

    return buildIndex(std::move(findings), options_.revealValues, summary);
}

CredentialIndex buildIndex(std::vector<CredentialFinding> findings,
                           bool revealValues, ScanSummary summary) {
    struct Merged {
        CredentialType type;
        Purpose purpose;
        std::string canonicalValue;
        std::vector<SourceLocation> locations;
        int bestScore = -1;
        std::map<std::string, int> bestFactors;
    };

    std::map<std::string, Merged> groups;
    summary.rawFindings = findings.size();

    for (CredentialFinding& finding : findings) {
        const std::string normalized = normalizeValue(finding.value);
        const std::string hash = sha256Hex(normalized);
        auto [it, inserted] = groups.try_emplace(hash);
        Merged& group = it->second;
        if (inserted) {
            group.type = finding.type;
            group.purpose = finding.purpose;
            group.canonicalValue = normalized;
        }
        // Score each occurrence and keep the strongest breakdown so the
        // merged entry reflects its riskiest source.
        const ScoreBreakdown breakdown = scoreFinding(finding);
        group.locations.push_back(std::move(finding.source));
        if (breakdown.score > group.bestScore) {
            group.bestScore = breakdown.score;
            group.bestFactors = breakdown.factors;
            group.type = finding.type;
            group.purpose = finding.purpose;
        }
    }

    CredentialIndex index;
    index.summary = std::move(summary);
    index.entries.reserve(groups.size());
    for (auto& [hash, group] : groups) {
        CredentialEntry entry;
        entry.type = group.type;
        entry.purpose = group.purpose;
        entry.valueHash = hash;
        entry.maskedValue = maskValue(group.canonicalValue);
        entry.fullValue = revealValues ? group.canonicalValue : std::string{};
        entry.valueLength = group.canonicalValue.size();
        entry.score = group.bestScore;
        entry.severity = severityFor(group.bestScore);
        entry.factors = std::move(group.bestFactors);
        entry.locations = std::move(group.locations);
        std::sort(entry.locations.begin(), entry.locations.end(),
                  [](const SourceLocation& left, const SourceLocation& right) {
                      if (left.path != right.path) {
                          return left.path < right.path;
                      }
                      if (left.line != right.line) {
                          return left.line < right.line;
                      }
                      return left.column < right.column;
                  });
        index.entries.push_back(std::move(entry));
    }

    std::sort(index.entries.begin(), index.entries.end(),
              [](const CredentialEntry& left, const CredentialEntry& right) {
                  if (left.score != right.score) {
                      return left.score > right.score;
                  }
                  return left.valueHash < right.valueHash;
              });
    index.summary.uniqueEntries = index.entries.size();
    return index;
}

} // namespace fwcidx
