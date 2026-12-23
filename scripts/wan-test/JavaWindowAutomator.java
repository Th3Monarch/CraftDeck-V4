import java.awt.Dimension;
import java.awt.Robot;
import java.awt.Toolkit;
import java.awt.event.KeyEvent;
import java.io.BufferedReader;
import java.io.FileWriter;
import java.io.InputStreamReader;
import java.io.PrintWriter;
import java.time.Instant;
import java.util.Arrays;
import java.util.List;

/**
 * Controlador grafico local para pruebas asistidas de Minecraft Java usando Java AWT Robot.
 * Verifica foco de ventana antes de cada accion; si pierde el foco, detiene inmediatamente las entradas.
 *
 * Uso:
 *   javac JavaWindowAutomator.java
 *   java JavaWindowAutomator --dry-run
 *   java JavaWindowAutomator --run --window-title "Minecraft" --code CD-TEST-1234 --log evidence.jsonl
 */
public class JavaWindowAutomator {
    private static String activeWindowTitle() {
        String os = System.getProperty("os.name", "").toLowerCase();
        if (!os.contains("win")) {
            return "";
        }
        String ps = "Add-Type @'\n"
            + "using System;\n"
            + "using System.Runtime.InteropServices;\n"
            + "using System.Text;\n"
            + "public static class Fg {\n"
            + "  [DllImport(\"user32.dll\")] public static extern IntPtr GetForegroundWindow();\n"
            + "  [DllImport(\"user32.dll\")] public static extern int GetWindowText(IntPtr h, StringBuilder s, int c);\n"
            + "  public static string Title() { var sb = new StringBuilder(256); GetWindowText(GetForegroundWindow(), sb, 256); return sb.ToString(); }\n"
            + "}\n"
            + "'@; [Fg]::Title()";
        try {
            Process p = new ProcessBuilder("powershell.exe", "-NoProfile", "-Command", ps).start();
            try (BufferedReader br = new BufferedReader(new InputStreamReader(p.getInputStream()))) {
                String line = br.readLine();
                p.waitFor();
                return line == null ? "" : line.trim();
            }
        } catch (Exception e) {
            return "";
        }
    }

    private static void logEvent(PrintWriter out, String event, String detail) {
        String esc = detail.replace("\\", "\\\\").replace("\"", "\\\"");
        String line = String.format("{\"ts\":\"%s\",\"event\":\"%s\",\"detail\":\"%s\"}", Instant.now().toString(), event, esc);
        System.out.println(line);
        if (out != null) {
            out.println(line);
            out.flush();
        }
    }

    private static boolean ensureFocus(String expectedTitle, PrintWriter out) {
        String current = activeWindowTitle();
        if (current.isEmpty() || !current.toLowerCase().contains(expectedTitle.toLowerCase())) {
            logEvent(out, "FOCUS_LOST", "Abortando entradas: ventana activa='" + current + "' != '" + expectedTitle + "'");
            return false;
        }
        return true;
    }

    private static void typeAscii(Robot r, String text) {
        for (char c : text.toCharArray()) {
            boolean upper = Character.isUpperCase(c);
            int code = KeyEvent.getExtendedKeyCodeForChar(c);
            if (code == KeyEvent.VK_UNDEFINED) continue;
            if (c == '-') {
                r.keyPress(KeyEvent.VK_MINUS);
                r.keyRelease(KeyEvent.VK_MINUS);
            } else {
                if (upper) r.keyPress(KeyEvent.VK_SHIFT);
                r.keyPress(code);
                r.keyRelease(code);
                if (upper) r.keyRelease(KeyEvent.VK_SHIFT);
            }
            r.delay(35);
        }
    }

    public static void main(String[] args) throws Exception {
        List<String> list = Arrays.asList(args);
        boolean dryRun = list.contains("--dry-run") || !list.contains("--run");
        String winTitle = "Minecraft";
        String testCode = "CD-TEST";
        String logPath = "";

        for (int i = 0; i < args.length - 1; i++) {
            if ("--window-title".equals(args[i])) winTitle = args[i + 1];
            if ("--code".equals(args[i])) testCode = args[i + 1].replaceAll("[^A-Za-z0-9\\-_ ]", "");
            if ("--log".equals(args[i])) logPath = args[i + 1];
        }

        PrintWriter writer = logPath.isEmpty() ? null : new PrintWriter(new FileWriter(logPath, true));
        try {
            Dimension screen = Toolkit.getDefaultToolkit().getScreenSize();
            Robot robot = new Robot();
            robot.setAutoDelay(40);
            if (dryRun) {
                logEvent(writer, "DRY_RUN_OK", "Robot inicializado en pantalla " + screen.width + "x" + screen.height + "; sin entradas enviadas. Java=" + System.getProperty("java.version"));
                return;
            }
            logEvent(writer, "RUN_START", "Esperando 5s para confirmar foco en '" + winTitle + "'");
            Thread.sleep(5000);
            if (!ensureFocus(winTitle, writer)) {
                System.exit(4);
            }
            // Paso 1: avanzar brevemente y retroceder
            logEvent(writer, "ACTION_MOVE", "W 400ms");
            robot.keyPress(KeyEvent.VK_W);
            Thread.sleep(400);
            robot.keyRelease(KeyEvent.VK_W);

            if (!ensureFocus(winTitle, writer)) System.exit(4);
            logEvent(writer, "ACTION_MOVE_BACK", "S 400ms");
            robot.keyPress(KeyEvent.VK_S);
            Thread.sleep(400);
            robot.keyRelease(KeyEvent.VK_S);

            // Paso 2: abrir chat y enviar codigo aleatorio de prueba
            if (!ensureFocus(winTitle, writer)) System.exit(4);
            logEvent(writer, "ACTION_CHAT", "Enviando codigo de prueba");
            robot.keyPress(KeyEvent.VK_T);
            robot.keyRelease(KeyEvent.VK_T);
            Thread.sleep(300);
            typeAscii(robot, testCode);
            robot.keyPress(KeyEvent.VK_ENTER);
            robot.keyRelease(KeyEvent.VK_ENTER);
            logEvent(writer, "RUN_COMPLETE", "Secuencia finalizada con foco verificado.");
        } finally {
            if (writer != null) writer.close();
        }
    }
}
