#include "http_server.hpp"

#include <arpa/inet.h>
#include <array>
#include <cerrno>
#include <cctype>
#include <csignal>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <netinet/in.h>
#include <poll.h>
#include <sstream>
#include <stdexcept>
#include <sys/socket.h>
#include <unistd.h>

namespace crashlab {
namespace {

constexpr std::size_t kMaxHeaderBytes = 64 * 1024;
constexpr std::size_t kMaxBodyBytes = 4 * 1024 * 1024;

std::string lower(std::string text) {
  for (char& c : text) {
    c = static_cast<char>(std::tolower(static_cast<unsigned char>(c)));
  }
  return text;
}

std::string urlDecode(std::string_view text, bool plus_as_space = false) {
  std::string out;
  out.reserve(text.size());
  for (std::size_t i = 0; i < text.size(); ++i) {
    const char c = text[i];
    if (c == '%' && i + 2 < text.size()) {
      const auto hex = [](char value) -> int {
        if (value >= '0' && value <= '9') return value - '0';
        if (value >= 'a' && value <= 'f') return value - 'a' + 10;
        if (value >= 'A' && value <= 'F') return value - 'A' + 10;
        return -1;
      };
      const int high = hex(text[i + 1]);
      const int low = hex(text[i + 2]);
      if (high >= 0 && low >= 0) {
        out.push_back(static_cast<char>((high << 4) | low));
        i += 2;
        continue;
      }
    }
    out.push_back(plus_as_space && c == '+' ? ' ' : c);
  }
  return out;
}

const char* reasonPhrase(int status) {
  switch (status) {
    case 200: return "OK";
    case 201: return "Created";
    case 204: return "No Content";
    case 400: return "Bad Request";
    case 404: return "Not Found";
    case 405: return "Method Not Allowed";
    case 409: return "Conflict";
    case 413: return "Payload Too Large";
    case 500: return "Internal Server Error";
    default: return "Error";
  }
}

bool sendAll(int socket, const char* data, std::size_t size) {
  while (size > 0) {
    const ssize_t written = ::send(socket, data, size, MSG_NOSIGNAL);
    if (written < 0) {
      if (errno == EINTR) continue;
      return false;
    }
    data += written;
    size -= static_cast<std::size_t>(written);
  }
  return true;
}

void sendResponse(int socket, const HttpResponse& response) {
  std::ostringstream headers;
  headers << "HTTP/1.1 " << response.status << ' ' << reasonPhrase(response.status)
          << "\r\nContent-Type: " << response.content_type
          << "\r\nContent-Length: " << response.body.size()
          << "\r\nConnection: close"
          << "\r\nX-Content-Type-Options: nosniff";
  for (const auto& [name, value] : response.headers) {
    headers << "\r\n" << name << ": " << value;
  }
  headers << "\r\n\r\n";
  const std::string head = headers.str();
  sendAll(socket, head.data(), head.size());
  if (!response.body.empty()) {
    sendAll(socket, response.body.data(), response.body.size());
  }
}

bool readRequest(int socket, HttpRequest& request, int& error_status,
                 std::string& error_message) {
  std::string data;
  std::array<char, 8192> buffer{};
  std::size_t header_end = std::string::npos;
  while ((header_end = data.find("\r\n\r\n")) == std::string::npos) {
    const ssize_t count = ::recv(socket, buffer.data(), buffer.size(), 0);
    if (count <= 0) {
      error_status = 400;
      error_message = "incomplete HTTP request";
      return false;
    }
    data.append(buffer.data(), static_cast<std::size_t>(count));
    if (data.size() > kMaxHeaderBytes) {
      error_status = 413;
      error_message = "request headers are too large";
      return false;
    }
  }

  std::istringstream stream(data.substr(0, header_end));
  std::string request_line;
  if (!std::getline(stream, request_line)) {
    error_status = 400;
    error_message = "missing request line";
    return false;
  }
  if (!request_line.empty() && request_line.back() == '\r') request_line.pop_back();
  std::istringstream request_parts(request_line);
  std::string version;
  if (!(request_parts >> request.method >> request.path >> version) ||
      !version.starts_with("HTTP/")) {
    error_status = 400;
    error_message = "malformed request line";
    return false;
  }
  const auto question = request.path.find('?');
  if (question != std::string::npos) {
    request.query = request.path.substr(question + 1);
    request.path.resize(question);
  }
  request.path = urlDecode(request.path);

  std::string line;
  while (std::getline(stream, line)) {
    if (!line.empty() && line.back() == '\r') line.pop_back();
    const auto colon = line.find(':');
    if (colon == std::string::npos) continue;
    std::string name = lower(line.substr(0, colon));
    std::string value = line.substr(colon + 1);
    const auto first = value.find_first_not_of(" \t");
    value = first == std::string::npos ? "" : value.substr(first);
    request.headers[name] = value;
  }

  std::size_t content_length = 0;
  if (const auto found = request.headers.find("content-length");
      found != request.headers.end()) {
    try {
      content_length = static_cast<std::size_t>(std::stoull(found->second));
    } catch (...) {
      error_status = 400;
      error_message = "invalid Content-Length";
      return false;
    }
    if (content_length > kMaxBodyBytes) {
      error_status = 413;
      error_message = "request body is too large";
      return false;
    }
  }
  request.body = data.substr(header_end + 4);
  while (request.body.size() < content_length) {
    const ssize_t count = ::recv(socket, buffer.data(), buffer.size(), 0);
    if (count <= 0) {
      error_status = 400;
      error_message = "incomplete request body";
      return false;
    }
    request.body.append(buffer.data(), static_cast<std::size_t>(count));
  }
  if (request.body.size() > content_length) request.body.resize(content_length);
  return true;
}

}  // namespace

HttpServer::HttpServer(CrashStore& store, std::string host, int port,
                       std::string web_root)
    : store_(store),
      host_(std::move(host)),
      port_(port),
      web_root_(std::move(web_root)) {}

HttpResponse HttpServer::jsonResponse(Json value, int status) {
  HttpResponse response;
  response.status = status;
  response.content_type = "application/json; charset=utf-8";
  response.body = value.dump();
  response.headers["Cache-Control"] = "no-store";
  return response;
}

HttpResponse HttpServer::errorResponse(int status, const std::string& message) {
  return jsonResponse(Json::Object{{"error", message}}, status);
}

HttpResponse HttpServer::serveStatic(const std::string& path) {
  std::string file_name;
  std::string content_type;
  if (path == "/" || path == "/index.html") {
    file_name = "index.html";
    content_type = "text/html; charset=utf-8";
  } else if (path == "/app.js") {
    file_name = "app.js";
    content_type = "text/javascript; charset=utf-8";
  } else if (path == "/styles.css") {
    file_name = "styles.css";
    content_type = "text/css; charset=utf-8";
  } else if (path == "/favicon.svg") {
    file_name = "favicon.svg";
    content_type = "image/svg+xml";
  } else {
    return HttpResponse{404, "text/plain; charset=utf-8", "Not found", {}};
  }

  const std::filesystem::path file_path =
      std::filesystem::path(web_root_) / file_name;
  std::ifstream input(file_path, std::ios::binary);
  if (!input) {
    return HttpResponse{404, "text/plain; charset=utf-8",
                        "Web asset not found: " + file_name, {}};
  }
  std::ostringstream contents;
  contents << input.rdbuf();
  HttpResponse response;
  response.content_type = content_type;
  response.body = contents.str();
  response.headers["Cache-Control"] = "no-cache";
  return response;
}

HttpResponse HttpServer::routeApi(const HttpRequest& request) {
  if (request.path == "/api/health") {
    return jsonResponse(Json::Object{
        {"ok", true},
        {"service", "crashlab"},
        {"reports", static_cast<std::uint64_t>(store_.reports().size())},
    });
  }
  if (request.path == "/api/clusters" || request.path == "/api/overview") {
    if (request.method != "GET") {
      return errorResponse(405, "use GET for this endpoint");
    }
    return jsonResponse(store_.overview());
  }
  if (request.path == "/api/reports" || request.path == "/api/import") {
    if (request.method == "GET") {
      return jsonResponse(store_.reportsJson());
    }
    if (request.method != "POST") {
      return errorResponse(405, "use GET or POST for this endpoint");
    }
    try {
      const Json payload = Json::parse(request.body);
      OperationResult inserted = store_.ingestMany(payload);
      if (!inserted.ok) return errorResponse(400, inserted.error);
      store_.save();
      return jsonResponse(inserted.value, 201);
    } catch (const std::exception& error) {
      return errorResponse(400, std::string("invalid JSON: ") + error.what());
    }
  }

  constexpr std::string_view prefix = "/api/clusters/";
  if (request.path.starts_with(prefix)) {
    std::string remainder = request.path.substr(prefix.size());
    if (request.method == "GET" && remainder.find('/') == std::string::npos) {
      for (const Cluster& cluster : store_.clusters()) {
        if (cluster.id == remainder) return jsonResponse(store_.clusterJson(cluster));
      }
      return errorResponse(404, "cluster not found");
    }

    if (request.method == "POST" && remainder.size() > 6 &&
        remainder.ends_with("/split")) {
      const std::string cluster_id = remainder.substr(0, remainder.size() - 6);
      try {
        const Json payload =
            request.body.empty() ? Json::Object{} : Json::parse(request.body);
        const Json* ids = payload.get("reportIds");
        if (!ids) ids = payload.get("ids");
        if (!ids || !ids->isArray()) {
          return errorResponse(400, "reportIds must be an array");
        }
        std::vector<std::string> report_ids;
        for (const Json& id : ids->asArray()) {
          if (!id.isString()) return errorResponse(400, "reportIds must contain strings");
          report_ids.push_back(id.asString());
        }
        const std::string label =
            payload.get("label") ? payload["label"].stringOr("") : "";
        OperationResult result = store_.splitCluster(cluster_id, report_ids, label);
        if (!result.ok) {
          return errorResponse(result.error.starts_with("cluster not found") ? 404 : 400,
                               result.error);
        }
        return jsonResponse(result.value);
      } catch (const std::exception& error) {
        return errorResponse(400, std::string("invalid JSON: ") + error.what());
      }
    }

    if (request.method == "POST" && remainder.size() > 8 &&
        remainder.ends_with("/restore")) {
      const std::string cluster_id = remainder.substr(0, remainder.size() - 8);
      OperationResult result = store_.restoreCluster(cluster_id);
      if (!result.ok) {
        return errorResponse(result.error.starts_with("cluster not found") ? 404 : 400,
                             result.error);
      }
      return jsonResponse(result.value);
    }
  }
  return errorResponse(404, "API route not found");
}

HttpResponse HttpServer::handle(const HttpRequest& request) {
  if (request.path == "/favicon.ico") {
    return HttpResponse{204, "image/x-icon", "", {}};
  }
  if (request.path.starts_with("/api/")) return routeApi(request);
  if (request.method == "OPTIONS") {
    HttpResponse response{204, "text/plain", "", {}};
    response.headers["Allow"] = "GET, POST, OPTIONS";
    return response;
  }
  if (request.method != "GET" && request.method != "HEAD") {
    HttpResponse response = errorResponse(405, "method not allowed");
    response.headers["Allow"] = "GET, HEAD";
    return response;
  }
  return serveStatic(request.path);
}

int HttpServer::run() {
  const int listener = ::socket(AF_INET, SOCK_STREAM, 0);
  if (listener < 0) {
    std::cerr << "crashlab: socket() failed: " << std::strerror(errno) << '\n';
    return 1;
  }
  int reuse = 1;
  ::setsockopt(listener, SOL_SOCKET, SO_REUSEADDR, &reuse, sizeof(reuse));

  sockaddr_in address{};
  address.sin_family = AF_INET;
  address.sin_port = htons(static_cast<std::uint16_t>(port_));
  const std::string bind_host = host_ == "localhost" ? "127.0.0.1" : host_;
  if (::inet_pton(AF_INET, bind_host.c_str(), &address.sin_addr) != 1) {
    std::cerr << "crashlab: invalid IPv4 host: " << host_ << '\n';
    ::close(listener);
    return 1;
  }
  if (::bind(listener, reinterpret_cast<sockaddr*>(&address), sizeof(address)) < 0) {
    std::cerr << "crashlab: cannot bind " << bind_host << ':' << port_
              << ": " << std::strerror(errno) << '\n';
    ::close(listener);
    return 1;
  }
  if (::listen(listener, 64) < 0) {
    std::cerr << "crashlab: listen() failed: " << std::strerror(errno) << '\n';
    ::close(listener);
    return 1;
  }

  socklen_t address_size = sizeof(address);
  if (::getsockname(listener, reinterpret_cast<sockaddr*>(&address), &address_size) == 0) {
    port_ = ntohs(address.sin_port);
  }
  std::cout << "CrashLab listening on http://" << bind_host << ':' << port_ << '\n'
            << "State: " << store_.dataPath() << '\n'
            << "Web root: " << web_root_ << std::endl;

  while (running_.load()) {
    pollfd descriptor{listener, POLLIN, 0};
    const int ready = ::poll(&descriptor, 1, 500);
    if (ready < 0) {
      if (errno == EINTR) continue;
      std::cerr << "crashlab: poll() failed: " << std::strerror(errno) << '\n';
      break;
    }
    if (ready == 0) continue;

    const int client = ::accept(listener, nullptr, nullptr);
    if (client < 0) {
      if (errno == EINTR) continue;
      std::cerr << "crashlab: accept() failed: " << std::strerror(errno) << '\n';
      continue;
    }
    timeval timeout{5, 0};
    ::setsockopt(client, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout));
    ::setsockopt(client, SOL_SOCKET, SO_SNDTIMEO, &timeout, sizeof(timeout));

    HttpRequest request;
    int error_status = 400;
    std::string error_message;
    HttpResponse response;
    if (!readRequest(client, request, error_status, error_message)) {
      response = errorResponse(error_status, error_message);
    } else {
      try {
        response = handle(request);
      } catch (const std::exception& error) {
        response = errorResponse(500, std::string("internal error: ") + error.what());
      }
    }
    sendResponse(client, response);
    std::cout << request.method << ' ' << request.path << " -> " << response.status
              << '\n';
    ::close(client);
  }
  ::close(listener);
  return 0;
}

}  // namespace crashlab
