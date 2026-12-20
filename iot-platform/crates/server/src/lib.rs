//! 智慧水务独立 Rust 物联网平台服务库（暴露路由与网关函数供集成测试复用）。

pub mod config;
pub mod routes;
pub mod state;
pub mod tcp_gateways;

pub use config::Config;
pub use routes::build_router;
pub use state::AppState;
pub use tcp_gateways::{run_hj212_server, run_sl651_server, spawn_mqtt_worker};
