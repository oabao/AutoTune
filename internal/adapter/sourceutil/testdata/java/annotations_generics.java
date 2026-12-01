import java.util.*;
import static java.util.Objects.requireNonNull;

public class Main {
    @Override
    public String toString() { return "Main"; }

    public <T> T identity(T v) { return v; }

    static class Inner {
        public int innerSum(int a, int b) { return a + b; }
    }

    public static void main(String[] args) {
        Main m = new Main();
        m.toString();
        m.identity("x");
        Inner in = new Inner();
        in.innerSum(1, 2);
    }
}
