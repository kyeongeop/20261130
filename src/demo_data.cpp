#include "crashlab/demo_data.hpp"

#include <array>
#include <iomanip>
#include <sstream>
#include <string>
#include <vector>

namespace crashlab {
namespace {

struct FrameSpec {
  std::string function;
  std::string file;
  int line;
};

struct Family {
  std::string name;
  std::string error;
  std::string summary;
  std::string input;
  std::vector<FrameSpec> frames;
  std::vector<std::string> builds;
  std::array<std::uint64_t, 4> occurrences;
  std::string day;
};

std::string frameLine(std::size_t index, std::uint32_t address,
                      const FrameSpec& spec, const std::string& build) {
  std::ostringstream out;
  out << '#' << index << " 0x" << std::hex << std::uppercase << std::setw(12)
      << std::setfill('0') << address << " in " << spec.function << " /work/"
      << build << "/src/" << spec.file << ':' << std::dec << spec.line << ":9";
  return out.str();
}

Json buildDemoReport(const Family& family, std::size_t index) {
  const std::string& build = family.builds[index % family.builds.size()];
  Json::Array frames;
  std::uint32_t address = 0x55d34a00u + static_cast<std::uint32_t>(index * 97 + 13);
  for (std::size_t frame = 0; frame < family.frames.size(); ++frame) {
    frames.push_back(frameLine(frame, address, family.frames[frame], build));
    address += 0x4c8u + static_cast<std::uint32_t>(frame * 31 + index);
  }
  std::ostringstream id;
  id << family.name << '-' << std::setw(2) << std::setfill('0') << (index + 1);
  std::ostringstream timestamp;
  timestamp << family.day << 'T' << std::setw(2) << std::setfill('0')
            << (8 + index * 2) << ':' << std::setw(2) << (7 + index * 11) % 60
            << ":00Z";
  std::string input = family.input;
  if (!input.empty()) {
    input += "\ntrace-id: " + std::to_string(4000 + index * 977) +
             "\nbuild: " + build + "\n";
  }
  return Json::Object{
      {"id", id.str()},
      {"build", build},
      {"errorType", family.error},
      {"stackFrames", std::move(frames)},
      {"input", input},
      {"inputSummary", family.summary},
      {"occurrences", family.occurrences[index % family.occurrences.size()]},
      {"timestamp", timestamp.str()},
  };
}

}  // namespace

Json demoReports() {
  const std::vector<std::string> asan_builds = {
      "asan-linux-1842", "asan-linux-1847", "asan-linux-1851"};
  const std::vector<std::string> mixed_builds = {
      "asan-linux-1847", "ubsan-linux-1851", "asan-linux-1855"};
  const std::vector<Family> families = {
      {"header-overflow",
       "heap-buffer-overflow",
       "POST /api/items · X-Trace header · body json",
       "POST /api/items HTTP/1.1\nHost: lab.local\nX-Trace: 7f3a9c\n"
       "Content-Type: application/json\n\n{\"name\":\"widget\",\"qty\":3}",
       {{"http::parse_header(char const*, unsigned long)", "http/parser.cpp", 84},
        {"http::handle_request(http::Request const&)", "http/server.cpp", 211},
        {"LLVMFuzzerTestOneInput", "fuzz/http_fuzzer.cpp", 63}},
       asan_builds,
       {5, 3, 2, 4},
       "2026-11-29"},
      {"session-uaf",
       "heap-use-after-free",
       "GET /api/session/current · Authorization bearer",
       "GET /api/session/current HTTP/1.1\nHost: lab.local\n"
       "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.signature\n",
       {{"session::lookup(std::string const&)", "session/store.cpp", 57},
        {"http::route_request(Request const&)", "http/router.cpp", 143},
        {"LLVMFuzzerTestOneInput", "fuzz/http_fuzzer.cpp", 71}},
       asan_builds,
       {2, 3, 1, 2},
       "2026-11-29"},
      {"jwt-stack",
       "stack-buffer-overflow",
       "JWT segment · alg HS256 · 3 dots",
       "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9."
       "eyJzdWIiOiJhZG1pbiIsInJvbGUiOiJvd25lciJ9.invalid-signature",
       {{"jwt::decode_segment(std::string_view, unsigned char*)", "auth/jwt.cpp", 126},
        {"auth::decode_authorization(std::string const&)", "auth/middleware.cpp", 49},
        {"LLVMFuzzerTestOneInput", "fuzz/http_fuzzer.cpp", 88}},
       asan_builds,
       {1, 2, 2, 1},
       "2026-11-30"},
      {"route-segv",
       "SEGV",
       "GET /api/projects/42/members · path params",
       "GET /api/projects/42/members?page=1&limit=50 HTTP/1.1\n"
       "Host: lab.local\nAccept: application/json\n",
       {{"router::match_route(std::string_view)", "http/router.cpp", 302},
        {"http::handle_request(http::Request const&)", "http/server.cpp", 198},
        {"LLVMFuzzerTestOneInput", "fuzz/http_fuzzer.cpp", 63}},
       asan_builds,
       {1, 1, 2, 1},
       "2026-11-30"},
      {"length-overflow",
       "signed-integer-overflow",
       "Content-Length: 9223372036854775807",
       "POST /api/upload HTTP/1.1\nHost: lab.local\n"
       "Content-Length: 9223372036854775807\n\nchunk-data",
       {{"http::parse_content_length(std::string_view)", "http/parser.cpp", 177},
        {"http::parse_header(char const*, unsigned long)", "http/parser.cpp", 92},
        {"LLVMFuzzerTestOneInput", "fuzz/http_fuzzer.cpp", 57}},
       mixed_builds,
       {1, 1, 1, 1},
       "2026-11-30"},
      {"chunk-copy",
       "heap-buffer-overflow",
       "Transfer-Encoding: chunked · size prefix 0xfe",
       "POST /api/import HTTP/1.1\nHost: lab.local\n"
       "Transfer-Encoding: chunked\n\nfe\\r\\n{\"rows\":[",
       {{"chunked::copy_chunk(unsigned char const*, unsigned long)", "http/chunked.cpp", 68},
        {"http::read_body(std::string const&)", "http/server.cpp", 255},
        {"LLVMFuzzerTestOneInput", "fuzz/http_fuzzer.cpp", 63}},
       asan_builds,
       {1, 1, 1, 1},
       "2026-11-30"},
      {"vec-container",
       "container-overflow",
       "multipart form · 3 boundaries · field name 64B",
       "POST /api/upload HTTP/1.1\nContent-Type: multipart/form-data; boundary=x\n\n"
       "--x\\r\\nContent-Disposition: form-data; name=\"file\"; filename=\"a.bin\"\\r\\n\\r\\n",
       {{"multipart::scan_boundaries(std::string_view)", "http/multipart.cpp", 214},
        {"http::read_body(std::string const&)", "http/server.cpp", 271},
        {"LLVMFuzzerTestOneInput", "fuzz/http_fuzzer.cpp", 102}},
       mixed_builds,
       {1, 1, 1, 0},
       "2026-11-30"},
      {"null-dispatch",
       "null-pointer-dereference",
       "QUERY /api/search?q=... · empty method",
       "QUERY /api/search?q=test HTTP/1.1\nHost: lab.local\n\n",
       {{"http::dispatch_method(std::string_view)", "http/dispatch.cpp", 39},
        {"http::handle_request(http::Request const&)", "http/server.cpp", 187},
        {"LLVMFuzzerTestOneInput", "fuzz/http_fuzzer.cpp", 63}},
       mixed_builds,
       {1, 0, 1, 1},
       "2026-12-01"},
  };

  Json::Array reports;
  for (const Family& family : families) {
    for (std::size_t index = 0; index < family.occurrences.size(); ++index) {
      if (family.occurrences[index] == 0) continue;
      reports.push_back(buildDemoReport(family, index));
    }
  }
  return reports;
}

}  // namespace crashlab
