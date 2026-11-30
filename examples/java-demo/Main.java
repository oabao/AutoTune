// java-demo：RSI 平台的 Java 示例程序（可 profile、可 benchmark、可优化的热点负载）。
//
// 核心热点是 sum 的 O(n) 循环，可用等差数列闭式解 n*(n-1)/2 优化为 O(1)。
// 输出结构化 JSON（对齐 go-demo 的 Result），供 Adapter 解析。
public class Main {
    static long sum(int n) {
        long total = 0;
        for (int i = 0; i < n; i++) total += i;
        return total;
    }

    public static void main(String[] args) {
        int n = 1000000;
        int rounds = 1;
        for (String a : args) {
            if (a.startsWith("--size=")) n = Integer.parseInt(a.substring(7));
            else if (a.startsWith("--rounds=")) rounds = Integer.parseInt(a.substring(9));
        }
        long start = System.nanoTime();
        long result = 0;
        for (int r = 0; r < rounds; r++) result = sum(n);
        double cpuS = (System.nanoTime() - start) / 1e9;
        long expected = (long) n * (n - 1) / 2;
        System.out.printf(
            "{\"status\":\"ok\",\"throughput\":%.3f,\"cpu_seconds\":%.6f,\"memory_bytes\":0,\"correctness\":%s,\"checksum\":\"%x\"}%n",
            cpuS > 0 ? rounds / cpuS : 0.0, cpuS,
            result == expected ? "true" : "false", result);
    }
}
