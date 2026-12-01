#include "fuzzlab/priority_queue.hpp"

namespace fuzzlab {

void PriorityQueue::enqueue(const std::string& id, std::int32_t priority,
                            std::uint64_t seq) {
  auto existing = index_.find(id);
  if (existing != index_.end()) {
    ordered_.erase(existing->second);
    index_.erase(existing);
  }
  QueueKey key{priority, seq, id};
  index_[id] = key;
  ordered_.insert(std::move(key));
}

std::string PriorityQueue::dequeue() {
  if (ordered_.empty()) return "";
  auto it = ordered_.begin();
  std::string id = it->id;
  index_.erase(id);
  ordered_.erase(it);
  return id;
}

bool PriorityQueue::remove(const std::string& id) {
  auto found = index_.find(id);
  if (found == index_.end()) return false;
  ordered_.erase(found->second);
  index_.erase(found);
  return true;
}

bool PriorityQueue::contains(const std::string& id) const {
  return index_.find(id) != index_.end();
}

std::string PriorityQueue::frontId() const {
  return ordered_.empty() ? "" : ordered_.begin()->id;
}

std::vector<QueueKey> PriorityQueue::snapshot() const {
  return {ordered_.begin(), ordered_.end()};
}

void PriorityQueue::clear() {
  ordered_.clear();
  index_.clear();
}

}  // namespace fuzzlab
