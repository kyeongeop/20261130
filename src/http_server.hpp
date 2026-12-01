#pragma once

#include "crashlab/crash_store.hpp"

#include <atomic>
#include <map>
#include <string>

namespace crashlab {

struct HttpRequest {
  std::string method;
  std::string path;
  std::string query;
  std::map<std::string, std::string> headers;
  std::string body;
};

struct HttpResponse {
  int status = 200;
  std::string content_type = "text/plain; charset=utf-8";
  std::string body;
  std::map<std::string, std::string> headers;
};

class HttpServer {
public:
  HttpServer(CrashStore& store, std::string host, int port, std::string web_root);

  int run();
  void requestStop() { running_.store(false); }

private:
  HttpResponse handle(const HttpRequest& request);
  HttpResponse routeApi(const HttpRequest& request);
  HttpResponse serveStatic(const std::string& path);
  HttpResponse jsonResponse(Json value, int status = 200);
  HttpResponse errorResponse(int status, const std::string& message);

  CrashStore& store_;
  std::string host_;
  int port_;
  std::string web_root_;
  std::atomic<bool> running_{true};
};

}  // namespace crashlab
