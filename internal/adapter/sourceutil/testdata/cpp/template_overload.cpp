#include <vector>
#include <cstdio>

namespace math {
template <typename T>
T sum(T a, T b) { return a + b; }
}

class A {
public:
    int sum(int x) { return x + 1; }
    long sum(long x) { return x + 2; }
    friend std::ostream& operator<<(std::ostream& os, const A& a) { return os; }
};

int A::sum(int x, int y) { return x + y; }

#ifdef ENABLE_FEATURE
  #include <x/feature.h>
#else
  #include <x/fallback.h>
#endif

int main() {
    math::sum<int>(1, 2);
    A a;
    a.sum(3);
    return 0;
}
