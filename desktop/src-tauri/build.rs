fn main() {
    // Listing app commands makes Tauri generate allow-<name> permissions, so the
    // capability file can name exactly which commands local pages may call.
    let manifest = tauri_build::AppManifest::new().commands(&[
        "list_profiles",
        "add_profile",
        "remove_profile",
        "open_dashboard",
        "refresh_all",
        "local_status",
        "local_start",
        "local_stop",
        "local_setup",
        "local_recreate_vm",
        "local_setup_progress",
        "local_install_lima",
        "local_open",
        "local_reveal_credentials",
        "local_set_docker_socket",
        "local_ports",
        "local_set_ports",
    ]);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest))
        .expect("tauri build failed");
}
