#include "test_framework.hpp"

#include <exception>
#include <iostream>

int main() {
    int failures = 0;
    for (const auto& test : fwctest::registry()) {
        try {
            test.body();
            std::cout << "[ PASS ] " << test.name << '\n';
        } catch (const std::exception& error) {
            ++failures;
            std::cout << "[ FAIL ] " << test.name << ": " << error.what()
                      << '\n';
        }
    }
    std::cout << fwctest::registry().size() - failures << '/'
              << fwctest::registry().size() << " tests passed\n";
    return failures == 0 ? 0 : 1;
}
