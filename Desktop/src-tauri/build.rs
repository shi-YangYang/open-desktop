use std::{
    env,
    path::{Path, PathBuf},
    process::Command,
};

fn run(command: &mut Command, step: &str) {
    let status = command.status().unwrap_or_else(|e| panic!("{step}: {e}"));
    assert!(status.success(), "{step}: {status}");
}

fn main() {
    let root = PathBuf::from(env::var_os("CARGO_MANIFEST_DIR").unwrap())
        .join("../..")
        .canonicalize()
        .unwrap();
    let out = PathBuf::from(env::var_os("OUT_DIR").unwrap());
    let release = env::var("PROFILE").unwrap() == "release";
    let target = env::var("CARGO_CFG_TARGET_OS").unwrap();
    let arch = match env::var("CARGO_CFG_TARGET_ARCH").as_deref() {
        Ok("aarch64") => "arm64",
        Ok("x86_64") => "amd64",
        _ => panic!("Desktop requires x64 or ARM64"),
    };
    let goos = match target.as_str() {
        "macos" if arch == "arm64" => "darwin",
        "macos" => panic!("macOS requires Apple Silicon (aarch64-apple-darwin)"),
        "linux" => "linux",
        "windows" if arch == "amd64" => "windows",
        _ => panic!("unsupported desktop target"),
    };
    for source in [
        "go.mod",
        "go.sum",
        "Desktop/core",
        "Desktop/archive.go",
        "Apple/login_darwin.m",
        "Session",
        "Peer",
        "Update",
        "internal",
        "Tools/release",
        "Ubuntu",
        "Mac",
        "Shared/Protocol.swift",
    ] {
        println!("cargo:rerun-if-changed=../../{source}");
    }
    for key in ["SPARK_DESKTOP_FLAGS", "SPARK_GO_CC", "CGO_CFLAGS"] {
        println!("cargo:rerun-if-env-changed={key}");
    }
    // generate_context! tracks the embedded UI files. UI-only edits must not
    // recompile the Go and Swift archives in this build script.
    println!("cargo:rerun-if-changed=build.rs");
    let flags = env::var("SPARK_DESKTOP_FLAGS").unwrap_or_else(|_| {
        // Direct cargo builds use the same origin validation as npm. Never
        // place the entire .env in the UI or in the binary.
        println!("cargo:rerun-if-changed=../../.env");
        let mut cmd = Command::new("go");
        cmd.current_dir(&root)
            .args(["run", "./Tools/release", "relay-flags"]);
        if !release {
            cmd.arg("--dev");
        }
        let result = cmd.output().expect("Go toolchain is required");
        assert!(
            result.status.success(),
            "{}",
            String::from_utf8_lossy(&result.stderr)
        );
        String::from_utf8(result.stdout).unwrap().trim().to_string()
    });
    // MSVC cannot consume Go's DWARF section names in a PE archive. Keep
    // Go buildinfo (used by signed updates), not unused release debug data.
    let flags = if release || target == "windows" {
        format!("-s -w {flags}")
    } else {
        flags
    };
    let mut go = Command::new("go");
    go.current_dir(&root)
        .env("GOOS", goos)
        .env("GOARCH", arch)
        .env("CGO_ENABLED", "1")
        .args([
            "build",
            "-trimpath",
            "-buildmode=c-archive",
            "-ldflags",
            &flags,
            "-o",
        ])
        .arg(out.join(if target == "windows" {
            "desktop.lib"
        } else {
            "libdesktop.a"
        }))
        .arg(if target == "windows" {
            println!("cargo:rerun-if-changed=../../Windows/archive_windows.go");
            "./Windows"
        } else {
            "./Desktop"
        });
    if let Some(cc) = env::var_os("SPARK_GO_CC") {
        go.env("CC", cc);
    }
    if target == "windows" {
        let cflags = env::var("CGO_CFLAGS").unwrap_or_else(|_| "-O2".into());
        go.env("CGO_CFLAGS", format!("{cflags} -g0"));
    }
    println!("cargo:rustc-link-search=native={}", out.display());
    if target == "macos" {
        go.env("MACOSX_DEPLOYMENT_TARGET", "14.0");
        // Both archives read the same checked-in bridge header; neither
        // depends on the other's output. Join before linking the app.
        std::thread::scope(|scope| {
            scope.spawn(|| run(&mut go, "Go desktop archive"));
            mac(&root, &out, release);
        });
    } else {
        run(&mut go, "Go desktop archive");
    }
    println!("cargo:rustc-link-lib=static=desktop");
    match target.as_str() {
        "macos" => {
            for framework in [
                "CoreFoundation",
                "Security",
                "SystemConfiguration",
                "Foundation",
            ] {
                println!("cargo:rustc-link-lib=framework={framework}");
            }
            println!("cargo:rustc-link-lib=resolv");
        }
        "windows" => {
            // MinGW's cgo thread startup references the out-of-line fprintf symbol.
            if env::var("CARGO_CFG_TARGET_ENV").as_deref() == Ok("msvc") {
                println!("cargo:rustc-link-lib=legacy_stdio_definitions");
            }
            for lib in [
                "winmm", "bcrypt", "ws2_32", "userenv", "ntdll", "iphlpapi", "advapi32", "crypt32",
            ] {
                println!("cargo:rustc-link-lib={lib}");
            }
        }
        _ => {}
    }
    tauri_build::build();
}

fn mac(root: &Path, out: &Path, release: bool) {
    let target = "arm64-apple-macos14.0";
    let mut swift = Command::new("swiftc");
    swift
        .current_dir(root)
        .args([
            "-emit-library",
            "-static",
            "-parse-as-library",
            "-swift-version",
            "5",
            if release { "-O" } else { "-Onone" },
            "-target",
            target,
            "-import-objc-header",
        ])
        .arg("Desktop/core/bridge_darwin.h")
        .args([
            "Shared/Protocol.swift",
            "Mac/Native.swift",
            "Mac/Desktop.swift",
            "Mac/ReadingStream.swift",
            "Mac/CaptureTiming.swift",
            "Mac/SystemSound.swift",
            "Mac/HostBar.swift",
            "-o",
        ])
        .arg(out.join("libsparkmac.a"));
    run(&mut swift, "macOS capture, audio and input");
    let info = Command::new("swiftc")
        .args(["-target", target, "-print-target-info"])
        .output()
        .unwrap();
    let info: serde_json::Value = serde_json::from_slice(&info.stdout).unwrap();
    for path in info["paths"]["runtimeLibraryPaths"].as_array().unwrap() {
        println!("cargo:rustc-link-search=native={}", path.as_str().unwrap());
    }
    println!("cargo:rustc-link-arg=-Wl,-rpath,/usr/lib/swift");
    println!("cargo:rustc-link-lib=static=sparkmac");
}
