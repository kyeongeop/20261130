#include "fuzzlab/ipc.hpp"

#include <cerrno>
#include <cstring>
#include <fcntl.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/un.h>
#include <unistd.h>

#include "fuzzlab/log.hpp"
#include "fuzzlab/util.hpp"

namespace fuzzlab::ipc {
namespace {

bool writeAll(int fd, const std::string& data) {
  std::size_t written = 0;
  while (written < data.size()) {
    const ssize_t n = ::send(fd, data.data() + written, data.size() - written, 0);
    if (n > 0) {
      written += static_cast<std::size_t>(n);
    } else if (n < 0 && errno == EINTR) {
      continue;
    } else {
      return false;
    }
  }
  return true;
}

bool readLine(int fd, std::string& line) {
  line.clear();
  char ch = 0;
  while (true) {
    ssize_t n = ::recv(fd, &ch, 1, 0);
    if (n == 1) {
      if (ch == '\n') return true;
      line.push_back(ch);
      if (line.size() > kMaxMessageBytes) return false;
    } else if (n < 0 && errno == EINTR) {
      continue;
    } else {
      return false;
    }
  }
}

}  // namespace

Server::~Server() { close(); }

bool Server::listen(const std::string& path, std::string& error) {
  close();
  fd_ = ::socket(AF_UNIX, SOCK_STREAM, 0);
  if (fd_ < 0) {
    error = "socket: " + util::errnoText(errno);
    return false;
  }
  ::unlink(path.c_str());

  sockaddr_un addr{};
  addr.sun_family = AF_UNIX;
  if (path.size() >= sizeof(addr.sun_path)) {
    error = "socket path too long";
    close();
    return false;
  }
  std::strncpy(addr.sun_path, path.c_str(), sizeof(addr.sun_path) - 1);
  if (::bind(fd_, reinterpret_cast<sockaddr*>(&addr), sizeof(addr)) < 0) {
    error = "bind: " + util::errnoText(errno);
    close();
    return false;
  }
  if (::chmod(path.c_str(), 0600) < 0) {
    log::warn("chmod socket: " + util::errnoText(errno));
  }
  if (::listen(fd_, 32) < 0) {
    error = "listen: " + util::errnoText(errno);
    close();
    return false;
  }
  const int flags = ::fcntl(fd_, F_GETFL, 0);
  ::fcntl(fd_, F_SETFL, flags | O_NONBLOCK);
  path_ = path;
  return true;
}

int Server::acceptConn() {
  for (;;) {
    const int fd = ::accept(fd_, nullptr, nullptr);
    if (fd >= 0) return fd;
    if (errno == EAGAIN || errno == EWOULDBLOCK) return -1;
    if (errno == EINTR) continue;
    log::error("accept: " + util::errnoText(errno));
    return -1;
  }
}

void Server::close() {
  if (fd_ >= 0) {
    ::close(fd_);
    fd_ = -1;
  }
  if (!path_.empty()) {
    ::unlink(path_.c_str());
    path_.clear();
  }
}

bool sendMessage(int fd, const proto::Message& message) {
  return writeAll(fd, message.encode());
}

bool recvMessage(int fd, proto::Message& message) {
  std::string wire;
  std::string line;
  while (readLine(fd, line)) {
    if (line == ".") {
      wire += ".\n";
      return proto::Message::decode(wire, message);
    }
    wire += line;
    wire.push_back('\n');
    if (wire.size() > kMaxMessageBytes) return false;
  }
  return false;
}

Client::~Client() { close(); }

bool Client::connect(const std::string& path, std::string& error) {
  close();
  fd_ = ::socket(AF_UNIX, SOCK_STREAM, 0);
  if (fd_ < 0) {
    error = "socket: " + util::errnoText(errno);
    return false;
  }
  sockaddr_un addr{};
  addr.sun_family = AF_UNIX;
  if (path.size() >= sizeof(addr.sun_path)) {
    error = "socket path too long";
    close();
    return false;
  }
  std::strncpy(addr.sun_path, path.c_str(), sizeof(addr.sun_path) - 1);
  if (::connect(fd_, reinterpret_cast<sockaddr*>(&addr), sizeof(addr)) < 0) {
    error = "connect: " + util::errnoText(errno);
    close();
    return false;
  }
  return true;
}

bool Client::roundTrip(const proto::Message& request, proto::Message& response) {
  if (fd_ < 0) return false;
  if (!sendMessage(fd_, request)) return false;
  return recvMessage(fd_, response);
}

void Client::close() {
  if (fd_ >= 0) {
    ::close(fd_);
    fd_ = -1;
  }
}

}  // namespace fuzzlab::ipc
