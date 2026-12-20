//! 智慧水务独立 Rust 物联网平台主进程入口。

use std::sync::Arc;

use sw_iot_server::{run_hj212_server, run_sl651_server, spawn_mqtt_worker, AppState, Config};
use sw_iot_storage::{
    BatchSink, HotStore, IngestPipeline, MemoryHotStore, MySqlSink, NoopSink, RedisHotStore,
};
use tokio::net::TcpListener;
use tokio::sync::watch;
use tracing::{error, info, warn};
use tracing_subscriber::EnvFilter;

#[tokio::main]
async fn main() {
    tracing_subscriber::fmt()
        .with_env_filter(
            EnvFilter::try_from_default_env().unwrap_or_else(|_| EnvFilter::new("info")),
        )
        .init();

    let config = Config::from_env();
    info!(
        "正在启动智慧水务物联网平台: http={}, hj212={:?}, sl651={:?}, auth_mode={:?}",
        config.http_addr, config.hj212_addr, config.sl651_addr, config.auth_mode
    );

    let hot_store: Arc<dyn HotStore> = match &config.redis_url {
        Some(url) => match RedisHotStore::connect(url).await {
            Ok(store) => {
                info!("已连接 Redis 热存储");
                Arc::new(store)
            }
            Err(e) => {
                error!("连接 Redis 失败({url}): {e}");
                std::process::exit(1);
            }
        },
        None => {
            warn!("未配置 IOT_REDIS_URL，使用内存热存储模式（MemoryHotStore）");
            Arc::new(MemoryHotStore::new())
        }
    };

    let (sink, mysql_sink): (Arc<dyn BatchSink>, Option<Arc<MySqlSink>>) = match &config.mysql_url {
        Some(url) => match MySqlSink::connect(url).await {
            Ok(mysql) => {
                info!("已连接 MySQL 批处理落库 sink");
                let arc = Arc::new(mysql);
                (arc.clone(), Some(arc))
            }
            Err(e) => {
                error!("连接 MySQL 失败: {e}");
                std::process::exit(1);
            }
        },
        None => {
            warn!("未配置 IOT_MYSQL_URL，使用空落库 sink（NoopSink）");
            (Arc::new(NoopSink), None)
        }
    };

    let (pipeline, pipeline_handle) = IngestPipeline::start(sink);
    let state = AppState::new(config.clone(), hot_store, pipeline, mysql_sink);
    let (shutdown_tx, shutdown_rx) = watch::channel(false);

    let mut tasks = Vec::new();

    if let Some(addr) = &config.hj212_addr {
        match TcpListener::bind(addr).await {
            Ok(listener) => {
                let st = Arc::clone(&state);
                let rx = shutdown_rx.clone();
                tasks.push(tokio::spawn(run_hj212_server(listener, st, rx)));
            }
            Err(e) => {
                error!("绑定 HJ 212 TCP 端口失败({addr}): {e}");
                std::process::exit(1);
            }
        }
    } else {
        info!("HJ 212-2017 TCP 网关已禁用");
    }

    if let Some(addr) = &config.sl651_addr {
        match TcpListener::bind(addr).await {
            Ok(listener) => {
                let st = Arc::clone(&state);
                let rx = shutdown_rx.clone();
                tasks.push(tokio::spawn(run_sl651_server(listener, st, rx)));
            }
            Err(e) => {
                error!("绑定 SL 651 TCP 端口失败({addr}): {e}");
                std::process::exit(1);
            }
        }
    } else {
        info!("SL 651-2014 TCP 网关已禁用");
    }

    if let Some(mqtt_handle) = spawn_mqtt_worker(&config, Arc::clone(&state), shutdown_rx.clone()) {
        tasks.push(mqtt_handle);
    }

    let http_listener = match TcpListener::bind(&config.http_addr).await {
        Ok(l) => l,
        Err(e) => {
            error!("绑定 HTTP 端口失败({}): {e}", config.http_addr);
            std::process::exit(1);
        }
    };
    let router = sw_iot_server::build_router(Arc::clone(&state));
    let mut http_shutdown = shutdown_rx.clone();
    let http_task = tokio::spawn(async move {
        let server = axum::serve(http_listener, router).with_graceful_shutdown(async move {
            let _ = http_shutdown.changed().await;
        });
        if let Err(e) = server.await {
            error!("HTTP 服务异常退出: {e}");
        }
    });
    tasks.push(http_task);

    info!("智慧水务物联网平台已就绪，监听 HTTP: {}", config.http_addr);
    wait_for_shutdown_signal().await;

    info!("收到停机信号，开始优雅关闭所有服务与批处理管道...");
    let _ = shutdown_tx.send(true);
    for task in tasks {
        let _ = task.await;
    }
    pipeline_handle.shutdown().await;
    info!("智慧水务物联网平台已干净退出");
}

async fn wait_for_shutdown_signal() {
    let ctrl_c = async {
        if let Err(e) = tokio::signal::ctrl_c().await {
            error!("监听 Ctrl+C 信号失败: {e}");
        }
    };

    #[cfg(unix)]
    let terminate = async {
        match tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate()) {
            Ok(mut sig) => {
                sig.recv().await;
            }
            Err(e) => {
                error!("监听 SIGTERM 信号失败: {e}");
                std::future::pending::<()>().await;
            }
        }
    };

    #[cfg(not(unix))]
    let terminate = std::future::pending::<()>();

    tokio::select! {
        _ = ctrl_c => {}
        _ = terminate => {}
    }
}
