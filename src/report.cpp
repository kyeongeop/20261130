#include "fwcidx/report.hpp"

#include <sstream>
#include <vector>

#include "fwcidx/masking.hpp"

namespace fwcidx {
namespace {

std::string escapeJson(const std::string& input) {
    std::string output;
    output.reserve(input.size() + 2);
    for (char ch : input) {
        switch (ch) {
        case '"':
            output += "\\\"";
            break;
        case '\\':
            output += "\\\\";
            break;
        case '\b':
            output += "\\b";
            break;
        case '\f':
            output += "\\f";
            break;
        case '\n':
            output += "\\n";
            break;
        case '\r':
            output += "\\r";
            break;
        case '\t':
            output += "\\t";
            break;
        default:
            const unsigned char uch = static_cast<unsigned char>(ch);
            if (uch < 0x20) {
                char buffer[7];
                std::snprintf(buffer, sizeof(buffer), "\\u%04x", uch);
                output += buffer;
            } else {
                output.push_back(ch);
            }
        }
    }
    return output;
}

class JsonWriter {
public:
    explicit JsonWriter(bool pretty) : pretty_(pretty) {}

    std::string str() const {
        return stream_.str();
    }

    void openObject() {
        beginValue();
        stream_ << "{";
        pushScope(true);
    }

    void closeObject() {
        popScope();
        newline();
        stream_ << "}";
    }

    void openArray() {
        beginValue();
        stream_ << "[";
        pushScope(false);
    }

    void closeArray() {
        popScope();
        newline();
        stream_ << "]";
    }

    void key(const std::string& name) {
        if (!scopeEmpty()) {
            stream_ << ",";
        }
        markUsed();
        newline();
        stream_ << '"' << escapeJson(name) << "\":";
        if (pretty_) {
            stream_ << ' ';
        }
        pendingValue_ = true;
    }

    void stringValue(const std::string& value) {
        beginValue();
        stream_ << '"' << escapeJson(value) << '"';
    }

    void numberValue(long long value) {
        beginValue();
        stream_ << value;
    }

    void boolValue(bool value) {
        beginValue();
        stream_ << (value ? "true" : "false");
    }

private:
    struct Scope {
        bool object;
        bool empty = true;
    };

    void pushScope(bool object) {
        scopes_.push_back({object, true});
    }

    void popScope() {
        scopes_.pop_back();
        if (!scopes_.empty()) {
            scopes_.back().empty = false;
        }
        pendingValue_ = false;
    }

    bool scopeEmpty() const {
        return scopes_.empty() || scopes_.back().empty;
    }

    void markUsed() {
        if (!scopes_.empty()) {
            scopes_.back().empty = false;
        }
    }

    void beginValue() {
        if (pendingValue_) {
            pendingValue_ = false;
            return;
        }
        if (!scopes_.empty() && !scopes_.back().object) {
            if (!scopeEmpty()) {
                stream_ << ",";
            }
            markUsed();
        }
        newline();
    }

    void newline() {
        if (pretty_) {
            stream_ << '\n';
            for (std::size_t i = 0; i < scopes_.size(); ++i) {
                stream_ << "  ";
            }
        }
    }

    std::ostringstream stream_;
    bool pretty_;
    std::vector<Scope> scopes_;
    bool pendingValue_ = false;
};

} // namespace

std::string toJson(const CredentialIndex& index,
                   const ReportOptions& options) {
    JsonWriter json(options.pretty);
    json.openObject();

    json.key("schema_version");
    json.stringValue("1.0");
    json.key("masked");
    json.boolValue(!options.revealValues);

    json.key("summary");
    json.openObject();
    json.key("files_scanned");
    json.numberValue(static_cast<long long>(index.summary.filesScanned));
    json.key("archives_opened");
    json.numberValue(static_cast<long long>(index.summary.archivesOpened));
    json.key("raw_findings");
    json.numberValue(static_cast<long long>(index.summary.rawFindings));
    json.key("unique_entries");
    json.numberValue(static_cast<long long>(index.summary.uniqueEntries));
    json.closeObject();

    json.key("entries");
    json.openArray();
    for (const CredentialEntry& entry : index.entries) {
        json.openObject();
        json.key("type");
        json.stringValue(toString(entry.type));
        json.key("purpose");
        json.stringValue(toString(entry.purpose));
        json.key("value_hash");
        json.stringValue(entry.valueHash);
        json.key("masked_value");
        json.stringValue(entry.maskedValue);
        if (options.revealValues && !entry.fullValue.empty()) {
            json.key("value");
            json.stringValue(entry.fullValue);
        }
        json.key("value_length");
        json.numberValue(static_cast<long long>(entry.valueLength));
        json.key("score");
        json.numberValue(entry.score);
        json.key("severity");
        json.stringValue(entry.severity);

        json.key("factors");
        json.openObject();
        for (const auto& [name, points] : entry.factors) {
            json.key(name);
            json.numberValue(points);
        }
        json.closeObject();

        json.key("locations");
        json.openArray();
        for (const SourceLocation& location : entry.locations) {
            json.openObject();
            json.key("path");
            json.stringValue(location.path);
            json.key("line");
            json.numberValue(static_cast<long long>(location.line));
            json.key("column");
            json.numberValue(static_cast<long long>(location.column));
            json.key("variable");
            json.stringValue(location.variable);
            json.key("evidence");
            json.stringValue(location.evidence);
            json.closeObject();
        }
        json.closeArray();
        json.closeObject();
    }
    json.closeArray();
    json.closeObject();
    return json.str();
}

std::string toText(const CredentialIndex& index,
                   const ReportOptions& options) {
    std::ostringstream out;
    out << "Embedded Credential Index\n"
        << "==========================\n"
        << "Files scanned:    " << index.summary.filesScanned << '\n'
        << "Archives opened:  " << index.summary.archivesOpened << '\n'
        << "Raw findings:     " << index.summary.rawFindings << '\n'
        << "Unique entries:   " << index.summary.uniqueEntries << '\n'
        << "Values are " << (options.revealValues ? "REVEALED" : "MASKED")
        << " by default\n\n";

    std::size_t ordinal = 1;
    for (const CredentialEntry& entry : index.entries) {
        out << '[' << ordinal++ << "] " << toString(entry.type)
            << " / " << toString(entry.purpose)
            << "  score=" << entry.score
            << " (" << entry.severity << ")\n"
            << "    value: "
            << (options.revealValues && !entry.fullValue.empty()
                    ? entry.fullValue
                    : entry.maskedValue)
            << "  (length=" << entry.valueLength
            << ", sha256=" << entry.valueHash.substr(0, 16) << ")\n"
            << "    factors:";
        for (const auto& [name, points] : entry.factors) {
            out << ' ' << name << '=' << points;
        }
        out << '\n';
        for (const SourceLocation& location : entry.locations) {
            out << "    - " << location.path << ':' << location.line;
            if (location.column > 0) {
                out << ':' << location.column;
            }
            out << "  [" << location.variable << "]\n";
            if (!location.evidence.empty()) {
                std::string evidence = location.evidence;
                const std::size_t newline = evidence.find('\n');
                if (newline != std::string::npos) {
                    evidence.resize(newline);
                }
                if (evidence.size() > 160) {
                    evidence.resize(157);
                    evidence += "...";
                }
                out << "      evidence: " << evidence << '\n';
            }
        }
        out << '\n';
    }
    return out.str();
}

} // namespace fwcidx
