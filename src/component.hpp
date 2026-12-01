#pragma once

#include <optional>
#include <string>
#include <vector>

namespace fw {

// Where a component identification came from. Declared in decreasing
// order of trust: an explicit manifest beats package metadata, which
// beats heuristics applied to binary content.
enum class Source { Manifest, PackageDb, PackageFile, BinarySignature, FileName };

const char* source_name(Source s);

struct Component {
  std::string name;
  // Empty when no reliable version evidence was found. Never guessed.
  std::string version;
  Source source = Source::FileName;
  std::string evidence; // file path or marker that produced this entry
};

// Case-insensitive component registry keyed by component name.
class Inventory {
public:
  // Inserts or merges a component. Higher-trust sources replace
  // lower-trust identifications of the same component.
  void add(Component c);

  const std::vector<Component>& components() const { return items_; }

private:
  std::vector<Component> items_;
};

} // namespace fw
