#include "fwindex/json.hpp"

#include <cstdio>
#include <map>
#include <ostream>
#include <sstream>
#include <string_view>
#include <vector>

namespace fwindex {
namespace {

class JsonWriter {
public:
    explicit JsonWriter(bool pretty) : pretty_(pretty) {}

    [[nodiscard]] std::string finish() {
        if (pretty_ && !out_.empty() && out_.back() != '\n') {
            out_.push_back('\n');
        }
        return std::move(out_);
    }

    void begin_object() {
        prefix_value();
        out_.push_back('{');
        scopes_.push_back(Scope{.object = true});
    }

    void end_object() {
        close_scope('}');
    }

    void begin_array() {
        prefix_value();
        out_.push_back('[');
        scopes_.push_back(Scope{.object = false});
    }

    void end_array() {
        close_scope(']');
    }

    void key(std::string_view name) {
        auto& scope = scopes_.back();
        if (!scope.first) {
            out_.push_back(',');
        }
        scope.first = false;
        newline();
        write_escaped(name);
        out_.push_back(':');
        if (pretty_) {
            out_.push_back(' ');
        }
        after_key_ = true;
    }

    void string(std::string_view value) {
        prefix_value();
        write_escaped(value);
    }

    void number(std::uint64_t value) {
        prefix_value();
        out_ += std::to_string(value);
    }

    void number(std::int64_t value) {
        prefix_value();
        out_ += std::to_string(value);
    }

    void boolean(bool value) {
        prefix_value();
        out_ += value ? "true" : "false";
    }

    void null() {
        prefix_value();
        out_ += "null";
    }

    void optional_string(const std::optional<std::string>& value) {
        if (value.has_value()) {
            string(*value);
        } else {
            null();
        }
    }

    void optional_number(const std::optional<std::uint64_t>& value) {
        if (value.has_value()) {
            number(*value);
        } else {
            null();
        }
    }

    void field(std::string_view name, std::string_view value) {
        key(name);
        string(value);
    }

    void field(std::string_view name, const std::string& value) {
        key(name);
        string(value);
    }

    void field(std::string_view name, const char* value) {
        key(name);
        string(value);
    }

    void field(std::string_view name, std::uint64_t value) {
        key(name);
        number(value);
    }

    void field(std::string_view name, std::int64_t value) {
        key(name);
        number(value);
    }

    void field(std::string_view name, bool value) {
        key(name);
        boolean(value);
    }

private:
    struct Scope {
        bool object = false;
        bool first = true;
    };

    void prefix_value() {
        if (after_key_) {
            after_key_ = false;
            return;
        }
        if (scopes_.empty()) {
            return;
        }
        auto& scope = scopes_.back();
        if (!scope.first) {
            out_.push_back(',');
        }
        scope.first = false;
        newline();
    }

    void close_scope(char close) {
        const auto was_empty = scopes_.back().first;
        scopes_.pop_back();
        if (!was_empty) {
            newline();
        }
        out_.push_back(close);
    }

    void newline() {
        if (!pretty_) {
            return;
        }
        out_.push_back('\n');
        out_.append(scopes_.size() * 2, ' ');
    }

    void write_escaped(std::string_view value) {
        out_.push_back('"');
        for (const unsigned char ch : value) {
            switch (ch) {
            case '"':
                out_ += "\\\"";
                break;
            case '\\':
                out_ += "\\\\";
                break;
            case '\b':
                out_ += "\\b";
                break;
            case '\f':
                out_ += "\\f";
                break;
            case '\n':
                out_ += "\\n";
                break;
            case '\r':
                out_ += "\\r";
                break;
            case '\t':
                out_ += "\\t";
                break;
            default:
                if (ch < 0x20) {
                    char buffer[7]{};
                    std::snprintf(buffer, sizeof(buffer), "\\u%04x", ch);
                    out_ += buffer;
                } else {
                    out_.push_back(static_cast<char>(ch));
                }
                break;
            }
        }
        out_.push_back('"');
    }

    bool pretty_ = false;
    bool after_key_ = false;
    std::string out_;
    std::vector<Scope> scopes_;
};

void write_format(JsonWriter& writer, const FormatInfo& format) {
    writer.begin_object();
    writer.field("name", format.name);
    writer.field("category", to_string(format.category));
    writer.field("mime", format.mime);
    writer.field("recognized", format.recognized);
    writer.field("readable", format.readable);
    writer.field("detection", format.detection);
    writer.field("compression", format.compression);
    writer.key("chain");
    writer.begin_array();
    for (const auto& item : format.chain) {
        writer.string(item);
    }
    writer.end_array();
    writer.end_object();
}

void write_source(JsonWriter& writer, const SourceLocation& source) {
    writer.begin_object();
    writer.key("parent_layer_id");
    writer.optional_string(source.parent_layer_id);
    writer.field("offset", source.offset);
    writer.field("size", source.size);
    writer.key("image_offset");
    writer.optional_number(source.image_offset);
    writer.field("anchor_offset", source.anchor_offset);
    writer.key("provenance");
    writer.begin_array();
    for (const auto& step : source.provenance) {
        writer.begin_object();
        writer.field("layer_id", step.layer_id);
        writer.field("offset", step.offset);
        writer.field("size", step.size);
        writer.end_object();
    }
    writer.end_array();
    writer.end_object();
}

void write_layer(JsonWriter& writer, const IndexLayer& layer) {
    writer.begin_object();
    writer.field("id", layer.id);
    writer.key("parent_id");
    writer.optional_string(layer.parent_id);
    writer.key("container_entry_id");
    writer.optional_string(layer.container_entry_id);
    writer.field("path", layer.path);
    writer.field("depth", static_cast<std::uint64_t>(layer.depth));
    writer.key("format");
    write_format(writer, layer.format);
    writer.key("source");
    write_source(writer, layer.source);
    writer.field("status", to_string(layer.status));
    writer.key("error");
    if (layer.error.empty()) {
        writer.null();
    } else {
        writer.string(layer.error);
    }
    writer.field("entry_count", static_cast<std::uint64_t>(layer.entry_ids.size()));
    writer.key("entry_ids");
    writer.begin_array();
    for (const auto& id : layer.entry_ids) {
        writer.string(id);
    }
    writer.end_array();
    writer.end_object();
}

void write_entry(JsonWriter& writer, const IndexEntry& entry) {
    writer.begin_object();
    writer.field("id", entry.id);
    writer.field("layer_id", entry.layer_id);
    writer.field("path", entry.path);
    writer.field("member_path", entry.member_path);
    writer.field("type", entry.type);
    writer.field("size", entry.size);
    writer.field("offset", entry.offset);
    writer.field("data_offset", entry.data_offset);
    writer.field("mode", static_cast<std::uint64_t>(entry.mode));
    writer.field("uid", entry.uid);
    writer.field("gid", entry.gid);
    writer.field("mtime", entry.mtime);
    writer.field("link", entry.link);
    writer.key("source");
    write_source(writer, entry.source);
    writer.end_object();
}

void write_summary(JsonWriter& writer, const IndexSummary& summary) {
    writer.begin_object();
    writer.field("segments", summary.segments);
    writer.field("layers", summary.layers);
    writer.field("entries", summary.entries);
    writer.field("files", summary.files);
    writer.field("directories", summary.directories);
    writer.field("links", summary.links);
    writer.field("failed_layers", summary.failed_layers);
    writer.field("identified_layers", summary.identified_layers);
    writer.field("unrecognized_bytes", summary.unrecognized_bytes);
    writer.end_object();
}

} // namespace

std::string render_json(const IndexDocument& document, bool pretty) {
    JsonWriter writer(pretty);
    writer.begin_object();
    writer.field("schema", "fwimage-index/v1");
    writer.field("generator", "fwimage-index");

    writer.key("image");
    writer.begin_object();
    writer.field("path", document.image_path);
    writer.field("size", document.image_size);
    writer.end_object();

    writer.key("summary");
    write_summary(writer, document.summary);

    writer.key("segments");
    writer.begin_array();
    for (const auto& layer : document.layers) {
        if (!layer.parent_id.has_value()) {
            write_layer(writer, layer);
        }
    }
    writer.end_array();

    writer.key("layers");
    writer.begin_array();
    for (const auto& layer : document.layers) {
        write_layer(writer, layer);
    }
    writer.end_array();

    writer.key("entries");
    writer.begin_array();
    for (const auto& entry : document.entries) {
        write_entry(writer, entry);
    }
    writer.end_array();

    std::map<std::string, std::vector<std::string>> path_index;
    for (const auto& entry : document.entries) {
        path_index[entry.path].push_back(entry.id);
    }
    writer.key("path_index");
    writer.begin_object();
    for (const auto& [path, ids] : path_index) {
        writer.key(path);
        writer.begin_array();
        for (const auto& id : ids) {
            writer.string(id);
        }
        writer.end_array();
    }
    writer.end_object();

    writer.end_object();
    return writer.finish();
}

} // namespace fwindex
