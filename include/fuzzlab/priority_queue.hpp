#pragma once

#include <cstdint>
#include <functional>
#include <set>
#include <string>
#include <unordered_map>
#include <vector>

namespace fuzzlab {

struct QueueKey {
  std::int32_t priority;
  std::uint64_t seq;
  std::string id;
};

struct QueueKeyLess {
  bool operator()(const QueueKey& a, const QueueKey& b) const {
    if (a.priority != b.priority) return a.priority > b.priority;
    if (a.seq != b.seq) return a.seq < b.seq;
    return a.id < b.id;
  }
};

class PriorityQueue {
 public:
  void enqueue(const std::string& id, std::int32_t priority, std::uint64_t seq);
  std::string dequeue();
  bool remove(const std::string& id);
  bool contains(const std::string& id) const;
  bool empty() const { return ordered_.empty(); }
  std::size_t size() const { return ordered_.size(); }
  std::string frontId() const;

  std::vector<QueueKey> snapshot() const;
  void clear();

 private:
  std::set<QueueKey, QueueKeyLess> ordered_;
  std::unordered_map<std::string, QueueKey> index_;
};

}  // namespace fuzzlab
