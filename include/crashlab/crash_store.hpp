#pragma once

#include "crashlab/json.hpp"
#include "crashlab/model.hpp"

#include <cstddef>
#include <optional>
#include <string>
#include <vector>

namespace crashlab {

struct OperationResult {
  bool ok = false;
  std::string error;
  Json value;

  static OperationResult success(Json value = Json(nullptr));
  static OperationResult failure(std::string error);
};

class CrashStore {
public:
  explicit CrashStore(std::string data_path);

  void loadOrSeed();
  void seedDemo();
  void save() const;

  OperationResult ingest(const Json& value);
  OperationResult ingestMany(const Json& value);
  OperationResult splitCluster(const std::string& cluster_id,
                               const std::vector<std::string>& report_ids,
                               const std::string& label);
  OperationResult restoreCluster(const std::string& cluster_id);

  std::vector<Cluster> clusters() const;
  LabStats stats() const;
  std::vector<std::string> builds() const;
  std::vector<std::string> errorTypes() const;
  const std::vector<CrashReport>& reports() const { return reports_; }
  const std::string& dataPath() const { return data_path_; }

  Json overview() const;
  Json reportsJson() const;
  Json clusterJson(const Cluster& cluster) const;
  Json reportJson(const CrashReport& report, bool include_frames = true) const;

private:
  CrashReport parseReport(const Json& value) const;
  std::optional<std::size_t> reportIndex(const std::string& id) const;
  std::optional<Cluster> clusterById(const std::string& id) const;
  std::string makeReportId(const CrashReport& report) const;
  static void touch(std::string& target, std::string value);

  std::string data_path_;
  std::vector<CrashReport> reports_;
  bool dirty_ = false;
};

}  // namespace crashlab
