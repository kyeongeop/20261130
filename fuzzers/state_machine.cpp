#include <stddef.h>
#include <stdint.h>

namespace {

// Deterministic finite-state machine with a deliberately small reachable
// state space. libFuzzer saturates its coverage quickly, which makes it the
// canonical target for the coverage-increment (stall) budget.
enum class State {
    Idle,
    Header,
    Body,
    Checksum,
    Done,
};

State transition(State state, uint8_t byte) {
    switch (state) {
        case State::Idle:
            return byte == 'S' ? State::Header : State::Idle;
        case State::Header:
            return byte == 'H' ? State::Body : State::Idle;
        case State::Body:
            if (byte == 'E') return State::Checksum;
            return byte == 0 ? State::Idle : State::Body;
        case State::Checksum:
            return byte == 0x7F ? State::Done : State::Idle;
        case State::Done:
            return State::Idle;
    }
    return State::Idle;
}

}  // namespace

extern "C" int LLVMFuzzerTestOneInput(const uint8_t* data, size_t size) {
    State state = State::Idle;
    for (size_t i = 0; i < size; ++i) {
        state = transition(state, data[i]);
    }
    return static_cast<int>(state);
}
