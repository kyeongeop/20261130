#pragma once

#include <string>

#include "fuzzlab/proto.hpp"

namespace fuzzlab::ipc {

constexpr std::size_t kMaxMessageBytes = 4 * 1024 * 1024;

class Server {
 public:
  Server() = default;
  ~Server();

  Server(const Server&) = delete;
  Server& operator=(const Server&) = delete;

  bool listen(const std::string& path, std::string& error);
  int acceptConn();
  int fd() const { return fd_; }
  void close();

 private:
  int fd_ = -1;
  std::string path_;
};

bool sendMessage(int fd, const proto::Message& message);
bool recvMessage(int fd, proto::Message& message);

class Client {
 public:
  Client() = default;
  ~Client();

  Client(const Client&) = delete;
  Client& operator=(const Client&) = delete;

  bool connect(const std::string& path, std::string& error);
  bool roundTrip(const proto::Message& request, proto::Message& response);
  void close();

 private:
  int fd_ = -1;
};

}  // namespace fuzzlab::ipc
