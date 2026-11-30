// cpp-demo：RSI 平台的 C++ 示例程序（可 profile、可 benchmark、可优化的热点负载）。
//
// 核心热点是 sum 的 O(n) 循环，可用等差数列闭式解 n*(n-1)/2 优化为 O(1)。
// 输出结构化 JSON（对齐 go-demo 的 Result），供 Adapter 解析。
#include <cstdio>
#include <cstdlib>
#include <ctime>
#include <string>

static long sum(int n) {
    long total = 0;
    for (int i = 0; i < n; i++) total += i;
    return total;
}

int main(int argc, char** argv) {
    int n = 1000000;
    int rounds = 1;
    for (int i = 1; i < argc; i++) {
        std::string a = argv[i];
        if (a.rfind("--size=", 0) == 0) n = atoi(a.c_str() + 7);
        else if (a.rfind("--rounds=", 0) == 0) rounds = atoi(a.c_str() + 9);
    }
    clock_t start = clock();
    long result = 0;
    for (int r = 0; r < rounds; r++) result = sum(n);
    double cpu_s = static_cast<double>(clock() - start) / CLOCKS_PER_SEC;
    long expected = static_cast<long>(n) * (n - 1) / 2;
    printf("{\"status\":\"ok\",\"throughput\":%.3f,\"cpu_seconds\":%.6f,\"memory_bytes\":0,\"correctness\":%s,\"checksum\":\"%lx\"}\n",
           cpu_s > 0 ? rounds / cpu_s : 0.0, cpu_s,
           result == expected ? "true" : "false", static_cast<unsigned long>(result));
    return 0;
}
