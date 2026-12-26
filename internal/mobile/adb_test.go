package mobile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeFakeADB(t *testing.T, body string) (binary, logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "calls.log")
	binary = filepath.Join(dir, "adb")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + logPath + "'\n" + body + "\n"
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake adb: %v", err)
	}
	return binary, logPath
}

func readCallLog(t *testing.T, logPath string) []string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		t.Fatalf("read call log: %v", err)
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func assertNoForbiddenADBCommands(t *testing.T, calls []string) {
	t.Helper()
	for _, call := range calls {
		lower := strings.ToLower(call)
		if strings.Contains(lower, "kill-server") {
			t.Errorf("adb call used kill-server: %q", call)
		}
		if strings.Contains(lower, "tcpip") {
			t.Errorf("adb call used tcpip automatically: %q", call)
		}
	}
}

func TestLocateADBDiscovery(t *testing.T) {
	noLookPath := func(string) (string, error) { return "", errors.New("not found") }
	envMap := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	only := func(paths ...string) func(string) bool {
		set := make(map[string]bool, len(paths))
		for _, path := range paths {
			set[path] = true
		}
		return func(path string) bool { return set[path] }
	}

	t.Run("PATH first", func(t *testing.T) {
		pathHit := filepath.Join("/opt", "bin", "adb")
		got, err := locateADB(
			func(name string) (string, error) {
				if name != "adb" {
					t.Fatalf("lookPath name = %q", name)
				}
				return pathHit, nil
			},
			envMap(map[string]string{"ANDROID_HOME": "/sdk"}),
			"/home/u", "darwin",
			only(pathHit, "/sdk/platform-tools/adb"),
		)
		if err != nil || got != pathHit {
			t.Fatalf("got %q, %v; want %q", got, err, pathHit)
		}
	})

	t.Run("ANDROID_HOME", func(t *testing.T) {
		want := "/sdk-home/platform-tools/adb"
		got, err := locateADB(noLookPath, envMap(map[string]string{"ANDROID_HOME": "/sdk-home"}), "/home/u", "linux", only(want))
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})

	t.Run("ANDROID_SDK_ROOT", func(t *testing.T) {
		want := "/sdk-root/platform-tools/adb"
		got, err := locateADB(noLookPath, envMap(map[string]string{"ANDROID_SDK_ROOT": "/sdk-root"}), "/home/u", "linux", only(want))
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})

	t.Run("darwin default SDK dir", func(t *testing.T) {
		want := filepath.Join("/Users/u", "Library", "Android", "sdk", "platform-tools", "adb")
		got, err := locateADB(noLookPath, envMap(nil), "/Users/u", "darwin", only(want))
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})

	t.Run("linux default SDK dir", func(t *testing.T) {
		want := filepath.Join("/home/u", "Android", "Sdk", "platform-tools", "adb")
		got, err := locateADB(noLookPath, envMap(nil), "/home/u", "linux", only(want))
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})

	t.Run("windows LOCALAPPDATA and exe suffix", func(t *testing.T) {
		want := filepath.Join(`C:\Users\u\AppData\Local`, "Android", "Sdk", "platform-tools", "adb.exe")
		got, err := locateADB(
			func(name string) (string, error) {
				if name != "adb.exe" {
					t.Fatalf("lookPath name = %q", name)
				}
				return "", errors.New("not found")
			},
			envMap(map[string]string{"LOCALAPPDATA": `C:\Users\u\AppData\Local`}),
			`C:\Users\u`, "windows",
			only(want),
		)
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})

	t.Run("missing returns sentinel and install hint", func(t *testing.T) {
		got, err := locateADB(noLookPath, envMap(nil), "/home/u", "darwin", func(string) bool { return false })
		if err == nil {
			t.Fatalf("got %q, want error", got)
		}
		if !errors.Is(err, ErrADBNotFound) {
			t.Fatalf("error %v does not wrap ErrADBNotFound", err)
		}
		for _, want := range []string{"platform-tools", "ANDROID_HOME", "ANDROID_SDK_ROOT"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q missing install hint %q", err.Error(), want)
			}
		}
	})

	t.Run("LocateADB uses PATH without touching a device", func(t *testing.T) {
		dir := t.TempDir()
		fake := filepath.Join(dir, "adb")
		if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		t.Setenv("ANDROID_HOME", "")
		t.Setenv("ANDROID_SDK_ROOT", "")
		got, err := LocateADB()
		if err != nil {
			t.Fatalf("LocateADB: %v", err)
		}
		if got != fake {
			t.Fatalf("LocateADB = %q, want %q", got, fake)
		}
	})

	t.Run("LocateADB uses ANDROID_HOME before default SDK dirs", func(t *testing.T) {
		emptyPath := t.TempDir()
		sdk := t.TempDir()
		platformTools := filepath.Join(sdk, "platform-tools")
		if err := os.MkdirAll(platformTools, 0o755); err != nil {
			t.Fatal(err)
		}
		fake := filepath.Join(platformTools, "adb")
		if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", emptyPath)
		t.Setenv("ANDROID_HOME", sdk)
		t.Setenv("ANDROID_SDK_ROOT", "")
		got, err := LocateADB()
		if err != nil {
			t.Fatalf("LocateADB: %v", err)
		}
		if got != fake {
			t.Fatalf("LocateADB = %q, want %q", got, fake)
		}
	})
}

func TestParseDevicesAllStatesAndFields(t *testing.T) {
	output := strings.Join([]string{
		"List of devices attached",
		"R58M12ABCDE           device usb:1-3 product:beyond1ltezt model:SM_G973F device:beyond1lte transport_id:1",
		"192.168.1.42:5555     device product:redfin model:Pixel_5 device:redfin transport_id:2",
		"emulator-5554         offline transport_id:3",
		"ZX1G22ABCD            unauthorized transport_id:4",
		"ab12cd34              no permissions (user in plugdev group; are your udev rules wrong?); see [http://developer.android.com/tools/device.html] usb:1-2",
		"serial-recovery       recovery transport_id:5",
		"",
	}, "\n")

	devices := ParseDevices(output)
	if len(devices) != 6 {
		t.Fatalf("parsed %d devices, want 6: %+v", len(devices), devices)
	}
	wantSerials := []string{"192.168.1.42:5555", "R58M12ABCDE", "ZX1G22ABCD", "ab12cd34", "emulator-5554", "serial-recovery"}
	for i, device := range devices {
		if device.Serial != wantSerials[i] {
			t.Fatalf("device[%d].Serial = %q, want %q", i, device.Serial, wantSerials[i])
		}
	}

	bySerial := make(map[string]Device, len(devices))
	for _, device := range devices {
		bySerial[device.Serial] = device
	}
	usb := bySerial["R58M12ABCDE"]
	if usb.State != DeviceStateDevice || !usb.USB || usb.Product != "beyond1ltezt" ||
		usb.Model != "SM_G973F" || usb.Device != "beyond1lte" || usb.TransportID != "1" {
		t.Errorf("USB device parsed as %+v", usb)
	}
	wifi := bySerial["192.168.1.42:5555"]
	if wifi.State != DeviceStateDevice || wifi.USB || wifi.Model != "Pixel_5" || wifi.TransportID != "2" {
		t.Errorf("Wi-Fi device parsed as %+v", wifi)
	}
	if got := bySerial["emulator-5554"]; got.State != DeviceStateOffline || got.TransportID != "3" || got.USB {
		t.Errorf("offline device parsed as %+v", got)
	}
	if got := bySerial["ZX1G22ABCD"]; got.State != DeviceStateUnauthorized || got.TransportID != "4" {
		t.Errorf("unauthorized device parsed as %+v", got)
	}
	noPerm := bySerial["ab12cd34"]
	if noPerm.State != DeviceStateNoPermissions || !noPerm.USB {
		t.Errorf("no-permissions device parsed as %+v", noPerm)
	}
	if got := bySerial["serial-recovery"]; got.State != "recovery" || got.TransportID != "5" {
		t.Errorf("recovery device parsed as %+v", got)
	}

	if !reflect.DeepEqual(devices, ParseDevices(output)) {
		t.Fatal("ParseDevices output is not deterministic")
	}
}

func TestADBCommandsWithFakeScript(t *testing.T) {
	body := `case "$1" in
devices)
	cat <<'OUT'
List of devices attached
SER123	device product:test model:Test_Phone device:test transport_id:7
OUT
	;;
pair)
	if [ "$3" = "123456" ]; then
		echo "Successfully paired to $2 [guid=adb-test]"
	elif [ "$3" = "000000" ]; then
		echo "Failed: Wrong password or connection was dropped."
	else
		echo "error: unable to pair with $2" >&2
		exit 1
	fi
	;;
connect)
	case "$2" in
	*:5555) echo "connected to $2" ;;
	*:5556) echo "already connected to $2" ;;
	*:5557) echo "failed to connect to '$2': Connection refused" ;;
	*) echo "cannot connect to $2: No route to host" ; exit 1 ;;
	esac
	;;
disconnect)
	if [ "$2" = "10.0.0.9:5559" ]; then
		echo "error: no such device '$2'"
	else
		echo "disconnected $2"
	fi
	;;
-s)
	shift 2
	op="$1"
	shift
	case "$op" in
	push) echo "1 file pushed, 0 skipped." ;;
	reverse)
		if [ "$1" = "--remove" ]; then
			echo "removed $2"
		else
			echo "reverse $1 -> $2"
		fi
		;;
	shell)
		case "$1" in
		"ps -A -o PID,ARGS")
			cat <<'PS'
PID ARGS
1 init
1234 app_process / com.genymobile.scrcpy.Server 5.2 scid=deadbeef log_level=info video=true audio=true audio_codec=raw control=true video_codec=h264
5678 app_process / com.genymobile.scrcpy.Server 5.2 scid=0123abcd log_level=info video=true audio=true audio_codec=raw control=true video_codec=h264
2345 sh -c ps -A -o PID,ARGS | grep com.genymobile.scrcpy.Server 5.2 scid=0123abcd
3456 app_process / com.genymobile.scrcpy.Server 5.2 scid=0123abcdExtra
9999 app_process / com.genymobile.scrcpy.Server 5.1 scid=0123abcd
PS
			;;
		kill) echo "killed $2" ;;
		rm) echo "removed $2" ;;
		CLASSPATH=*) echo "server-ready-output" ;;
		*) echo "unexpected shell: $*" >&2; exit 1 ;;
		esac
		;;
	*) echo "unexpected op: $op" >&2; exit 1 ;;
	esac
	;;
*)
	echo "unexpected top-level: $*" >&2
	exit 1
	;;
esac`
	binary, logPath := writeFakeADB(t, body)
	adb := NewADBWithBinary(binary)
	ctx := context.Background()

	devices, err := adb.ListDevices(ctx)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	if len(devices) != 1 || devices[0].Serial != "SER123" || devices[0].Model != "Test_Phone" || devices[0].TransportID != "7" {
		t.Fatalf("ListDevices = %+v", devices)
	}

	if out, err := adb.Pair(ctx, "192.168.1.5:37123", "123456"); err != nil || !strings.Contains(out, "Successfully paired") {
		t.Fatalf("Pair success = %q, %v", out, err)
	}
	if _, err := adb.Pair(ctx, "192.168.1.5:37123", "000000"); err == nil || !strings.Contains(err.Error(), "Failed") {
		t.Fatalf("Pair wrong-code error = %v", err)
	}
	if _, err := adb.Pair(ctx, "192.168.1.5:37123", "999999"); err == nil || !errors.Is(err, ErrADBCommand) {
		t.Fatalf("Pair command-failure error = %v", err)
	}
	if _, err := adb.Pair(ctx, "bad-host-port", "123456"); err == nil {
		t.Fatal("Pair accepted invalid host:port")
	}
	if _, err := adb.Pair(ctx, "192.168.1.5:37123", "12a456"); err == nil {
		t.Fatal("Pair accepted non-digit code")
	}

	callsBefore := len(readCallLog(t, logPath))
	if _, err := adb.Pair(ctx, "bad-host-port", "123456"); err == nil {
		t.Fatal("Pair accepted invalid host:port")
	}
	if got := len(readCallLog(t, logPath)); got != callsBefore {
		t.Fatalf("invalid Pair invoked adb: %d -> %d calls", callsBefore, got)
	}

	if out, err := adb.Connect(ctx, "192.168.1.5:5555"); err != nil || !strings.Contains(out, "connected to") {
		t.Fatalf("Connect = %q, %v", out, err)
	}
	if out, err := adb.Connect(ctx, "192.168.1.5:5556"); err != nil || !strings.Contains(out, "already connected") {
		t.Fatalf("Connect already = %q, %v", out, err)
	}
	if _, err := adb.Connect(ctx, "192.168.1.5:5557"); err == nil {
		t.Fatal("Connect accepted 'failed to connect' output as success")
	}
	if _, err := adb.Connect(ctx, "192.168.1.5:5558"); err == nil || !errors.Is(err, ErrADBCommand) {
		t.Fatalf("Connect command failure = %v", err)
	}
	if _, err := adb.Disconnect(ctx, "10.0.0.9:5559"); err == nil {
		t.Fatal("Disconnect accepted error output as success")
	}
	if out, err := adb.Disconnect(ctx, "192.168.1.5:5555"); err != nil || !strings.HasPrefix(out, "disconnected") {
		t.Fatalf("Disconnect = %q, %v", out, err)
	}
	if _, err := adb.Disconnect(ctx, ""); err == nil {
		t.Fatal("Disconnect accepted empty host:port")
	}

	if out, err := adb.ReverseAdd(ctx, "SER123", "localabstract:scrcpy_0123abcd", "tcp:40123"); err != nil || !strings.Contains(out, "reverse") {
		t.Fatalf("ReverseAdd = %q, %v", out, err)
	}
	if out, err := adb.ReverseRemove(ctx, "SER123", "localabstract:scrcpy_0123abcd"); err != nil || !strings.Contains(out, "removed") {
		t.Fatalf("ReverseRemove = %q, %v", out, err)
	}
	if _, err := adb.ReverseAdd(ctx, "SER123", "-bad", "tcp:1"); err == nil {
		t.Fatal("ReverseAdd accepted flag-looking remote spec")
	}

	jarPath := filepath.Join(t.TempDir(), "server.jar")
	if err := os.WriteFile(jarPath, []byte("jar-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	deviceJar := "/data/local/tmp/scrcpy-server-mobile-0123abcd.jar"
	if err := adb.Push(ctx, "SER123", jarPath, deviceJar); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if err := adb.Push(ctx, "SER123", filepath.Join(t.TempDir(), "missing.jar"), deviceJar); err == nil {
		t.Fatal("Push accepted missing local file")
	}
	if err := adb.Push(ctx, "SER123", jarPath, "/sdcard/evil.jar"); err == nil {
		t.Fatal("Push accepted path outside /data/local/tmp")
	}
	if err := adb.RemoveFile(ctx, "SER123", deviceJar); err != nil {
		t.Fatalf("RemoveFile: %v", err)
	}
	if err := adb.RemoveFile(ctx, "SER123", "/data/local/tmp/bad;rm"); err == nil {
		t.Fatal("RemoveFile accepted shell metacharacters")
	}

	proc, err := adb.StartServer(ctx, "SER123", deviceJar, "0123abcd")
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	select {
	case <-proc.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("fake server process did not exit")
	}
	if !strings.Contains(proc.Output(), "server-ready-output") {
		t.Fatalf("captured server output = %q", proc.Output())
	}
	if err := proc.Err(); err != nil {
		t.Fatalf("server wait err = %v", err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatalf("Kill after exit = %v", err)
	}

	if err := adb.KillOwnServer(ctx, "SER123", "0123abcd"); err != nil {
		t.Fatalf("KillOwnServer: %v", err)
	}

	calls := readCallLog(t, logPath)
	assertNoForbiddenADBCommands(t, calls)
	var killCalls []string
	for _, call := range calls {
		if strings.Contains(call, " shell kill ") {
			killCalls = append(killCalls, call)
		}
	}
	wantKillSuffix := "-s SER123 shell kill 5678"
	if len(killCalls) != 1 || !strings.HasSuffix(killCalls[0], wantKillSuffix) {
		t.Fatalf("kill calls = %v, want exactly %q", killCalls, wantKillSuffix)
	}
	required := []string{
		"pair 192.168.1.5:37123 123456",
		"-s SER123 reverse localabstract:scrcpy_0123abcd tcp:40123",
		"-s SER123 reverse --remove localabstract:scrcpy_0123abcd",
		"-s SER123 push " + jarPath + " " + deviceJar,
		"-s SER123 shell rm -f " + deviceJar,
		"-s SER123 shell CLASSPATH=" + deviceJar + " app_process / com.genymobile.scrcpy.Server 5.2 scid=0123abcd log_level=info video=true audio=true audio_codec=raw control=true video_codec=h264",
	}
	for _, want := range required {
		found := false
		for _, call := range calls {
			if call == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing adb invocation %q in log:\n%s", want, strings.Join(calls, "\n"))
		}
	}
}

func TestBuildServerArgsExactAndValidation(t *testing.T) {
	serial := "R58M12ABCDE"
	jar := "/data/local/tmp/scrcpy-server-mobile-0a1b2c3d.jar"
	scid := "0a1b2c3d"
	args, err := BuildServerArgs(serial, jar, scid)
	if err != nil {
		t.Fatalf("BuildServerArgs: %v", err)
	}
	want := []string{
		"-s", serial, "shell",
		"CLASSPATH=" + jar + " app_process / com.genymobile.scrcpy.Server 5.2 scid=" + scid +
			" log_level=info video=true audio=true audio_codec=raw control=true video_codec=h264",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %#v\nwant %#v", args, want)
	}
	joined := strings.Join(args, " ")
	wantLine := "-s " + serial + " shell CLASSPATH=" + jar + " app_process / com.genymobile.scrcpy.Server 5.2 scid=" + scid +
		" log_level=info video=true audio=true audio_codec=raw control=true video_codec=h264"
	if joined != wantLine {
		t.Fatalf("joined args = %q, want %q", joined, wantLine)
	}

	bad := []struct {
		name, serial, jar, scid string
	}{
		{"uppercase scid", serial, jar, "0A1B2C3D"},
		{"short scid", serial, jar, "0a1b2c3"},
		{"non-hex scid", serial, jar, "0a1b2c3z"},
		{"bad serial", "bad serial", jar, scid},
		{"jar outside tmp", serial, "/sdcard/scrcpy.jar", scid},
		{"jar traversal", serial, "/data/local/tmp/../x.jar", scid},
		{"jar shell meta", serial, "/data/local/tmp/a;b.jar", scid},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := BuildServerArgs(tc.serial, tc.jar, tc.scid); err == nil {
				t.Fatal("BuildServerArgs accepted invalid input")
			}
		})
	}
}

func TestGenerateScidFormatAndRange(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 200; i++ {
		scid, err := GenerateScid()
		if err != nil {
			t.Fatalf("GenerateScid: %v", err)
		}
		if err := validateScid(scid); err != nil {
			t.Fatalf("GenerateScid returned %q: %v", scid, err)
		}
		value, err := strconv.ParseUint(scid, 16, 32)
		if err != nil {
			t.Fatalf("parse scid %q: %v", scid, err)
		}
		if value == 0 || value > 0x7fffffff {
			t.Fatalf("scid %q = %d, want non-zero 31-bit", scid, value)
		}
		seen[scid] = true
	}
	if len(seen) < 2 {
		t.Fatal("GenerateScid returned the same value repeatedly")
	}
}

func TestADBMissingBinaryIsTyped(t *testing.T) {
	adb := NewADBWithBinary(filepath.Join(t.TempDir(), "no-adb-here"))
	_, err := adb.ListDevices(context.Background())
	if err == nil {
		t.Fatal("ListDevices succeeded without adb")
	}
	if !errors.Is(err, ErrADBNotFound) {
		t.Fatalf("error %v does not wrap ErrADBNotFound", err)
	}
	if !strings.Contains(err.Error(), "platform-tools") {
		t.Fatalf("error %q missing install hint", err.Error())
	}
}
