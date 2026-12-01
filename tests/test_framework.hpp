#pragma once

#include <functional>
#include <iostream>
#include <sstream>
#include <string>
#include <vector>

namespace fwctest {

struct TestCase {
    std::string name;
    std::function<void()> body;
};

inline std::vector<TestCase>& registry() {
    static std::vector<TestCase> cases;
    return cases;
}

struct Registrar {
    Registrar(const std::string& name, std::function<void()> body) {
        registry().push_back({name, std::move(body)});
    }
};

inline void fail(const std::string& message, const char* file, int line) {
    std::ostringstream out;
    out << file << ':' << line << ": " << message;
    throw std::runtime_error(out.str());
}

template <typename Left, typename Right>
void assertEqual(const Left& actual, const Right& expected,
                 const char* expression, const char* file, int line) {
    if (!(actual == expected)) {
        std::ostringstream out;
        out << "assertion failed: " << expression
            << "\n  actual:   " << actual
            << "\n  expected: " << expected;
        fail(out.str(), file, line);
    }
}

inline void assertTrue(bool condition, const char* expression,
                       const char* file, int line) {
    if (!condition) {
        fail(std::string("assertion failed: ") + expression, file, line);
    }
}

} // namespace fwctest

#define TEST_CASE(name)                                                      \
    static void name();                                                      \
    static ::fwctest::Registrar registrar_##name(#name, name);               \
    static void name()

#define CHECK_EQ(actual, expected)                                           \
    ::fwctest::assertEqual((actual), (expected), #actual " == " #expected,  \
                           __FILE__, __LINE__)

#define CHECK_TRUE(condition)                                                \
    ::fwctest::assertTrue((condition), #condition, __FILE__, __LINE__)
