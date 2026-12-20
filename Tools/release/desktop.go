package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"spark-sharkode/Update"
)

func runBuild(cmd *exec.Cmd, env ...string) error {
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), env...)
	return cmd.Run()
}

// Tauri embeds the UI; build.rs links the Go archive and native platform
// adapters. The user's public relay setting is the only .env input.
func buildDesktop(target, arch, out, flags string, dev bool) error {
	if target == "ubuntu" && (runtime.GOOS != "linux" || runtime.GOARCH != arch) {
		return ubuntuDocker(arch, out, flags, dev)
	}
	dir := os.Getenv("CARGO_TARGET_DIR")
	if dir == "" {
		dir = filepath.Join("build", "cargo")
	}
	profile := "release"
	args := []string{"build", "--manifest-path", "Desktop/src-tauri/Cargo.toml", "--locked", "--target-dir", dir}
	if dev {
		profile = "debug"
	} else {
		args = append(args, "--release")
	}
	env := []string{"SPARK_DESKTOP_FLAGS=" + flags, fmt.Sprintf(`TAURI_CONFIG={"version":%q}`, update.Version)}
	if target == "macos" {
		env = append(env, "MACOSX_DEPLOYMENT_TARGET=14.0")
	}
	if target == "windows" {
		const triple = "x86_64-pc-windows-msvc"
		args = append(args, "--target", triple)
		dir = filepath.Join(dir, triple)
		if runtime.GOOS != "windows" {
			if os.Getenv("CARGO_TARGET_X86_64_PC_WINDOWS_MSVC_LINKER") == "" {
				args = append([]string{"xwin"}, args...)
			}
			if os.Getenv("SPARK_GO_CC") == "" {
				cc, err := exec.LookPath("x86_64-w64-mingw32-gcc")
				if err != nil {
					return errors.New("需要 LLVM-MinGW x64；请将其 bin 加入 PATH 或设置 SPARK_GO_CC")
				}
				env = append(env, "SPARK_GO_CC="+cc)
			}
		}
	}
	if err := runBuild(exec.Command("cargo", args...), env...); err != nil {
		return err
	}
	return copyClient(filepath.Join(dir, profile, filepath.Base(out)), out)
}

func copyClient(src, dst string) error {
	r, err := os.Open(src)
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := os.CreateTemp(filepath.Dir(dst), ".client-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, r)
	if err == nil {
		err = f.Chmod(0755)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), dst)
}

// On non-Ubuntu build hosts, let Docker supply the native GTK/Go/Rust
// toolchain. Only the selected binary is exported; no image is published.
func ubuntuDocker(arch, out, flags string, dev bool) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("跨平台构建 Ubuntu 需要 Docker Buildx，或在相同架构的 Ubuntu 上本地构建")
	}
	profile := "release"
	if dev {
		profile = "dev"
	}
	return runBuild(exec.Command("docker", "buildx", "build", "--platform", "linux/"+arch,
		"--file", "Tools/build-ubuntu.Dockerfile", "--build-arg", "PROFILE="+profile,
		"--build-arg", "SPARK_DESKTOP_FLAGS", "--output", "type=local,dest="+filepath.Dir(out), "."),
		"SPARK_DESKTOP_FLAGS="+flags)
}

func buildLauncher(arch, path string) error {
	return runBuild(exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", path, "./Ubuntu/launcher"),
		"GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
}
