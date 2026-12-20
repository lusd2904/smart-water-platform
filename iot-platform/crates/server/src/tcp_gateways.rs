//! HJ 212-2017 / SL 651-2014 TCP 网关与可选 `rumqttc` MQTT 订阅器。

use std::sync::atomic::Ordering;
use std::sync::Arc;
use std::time::Duration;

use bytes::{Buf, BytesMut};
use chrono::Utc;
use rumqttc::{AsyncClient, Event, MqttOptions, Packet, QoS};
use sw_iot_core::{AuthError, ProtocolKind};
use sw_iot_protocols::hj212;
use sw_iot_protocols::mqtt_http::{
    parse_adapter_heartbeat, parse_adapter_topic, parse_telemetry_json, parse_telemetry_topic,
};
use sw_iot_protocols::sl651;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::watch;
use tokio::task::JoinHandle;
use tracing::{error, info, warn};

use crate::config::{parse_mqtt_url, Config};
use crate::state::AppState;

/// 单连接接收缓冲区上限（防止恶意超长帧耗尽内存）。
const MAX_FRAME_BUF: usize = 64 * 1024;

/// 运行 HJ 212-2017 TCP 网关服务，收到关闭信号后平滑停止监听。
pub async fn run_hj212_server(
    listener: TcpListener,
    state: Arc<AppState>,
    mut shutdown: watch::Receiver<bool>,
) {
    let addr = listener.local_addr().ok();
    info!("HJ 212-2017 TCP 网关已启动: {:?}", addr);

    loop {
        tokio::select! {
            biased;
            res = shutdown.changed() => {
                if res.is_err() || *shutdown.borrow() {
                    info!("HJ 212-2017 TCP 网关收到停机信号，停止接收新连接");
                    break;
                }
            }
            accepted = listener.accept() => {
                match accepted {
                    Ok((stream, peer)) => {
                        let st = Arc::clone(&state);
                        let sd = shutdown.clone();
                        tokio::spawn(async move {
                            if let Err(e) = handle_hj212_conn(stream, st, sd).await {
                                warn!("HJ 212 连接({peer})处理异常: {e}");
                            }
                        });
                    }
                    Err(e) => {
                        warn!("HJ 212 接收连接失败: {e}");
                    }
                }
            }
        }
    }
}

async fn handle_hj212_conn(
    mut stream: TcpStream,
    state: Arc<AppState>,
    mut shutdown: watch::Receiver<bool>,
) -> std::io::Result<()> {
    let mut buf = BytesMut::with_capacity(2048);
    let mut tmp = [0u8; 2048];

    loop {
        tokio::select! {
            biased;
            res = shutdown.changed() => {
                if res.is_err() || *shutdown.borrow() {
                    break;
                }
            }
            read_res = stream.read(&mut tmp) => {
                let n = read_res?;
                if n == 0 {
                    break;
                }
                if buf.len() + n > MAX_FRAME_BUF {
                    warn!("HJ 212 连接缓冲区超限，清空并丢弃");
                    buf.clear();
                    state.protocol_metrics.record_rejected(ProtocolKind::Hj212);
                    continue;
                }
                buf.extend_from_slice(&tmp[..n]);

                while let Some(pos) = buf.windows(2).position(|w| w == b"\r\n") {
                    let line_bytes = buf.split_to(pos + 2);
                    let Ok(line) = std::str::from_utf8(&line_bytes) else {
                        warn!("HJ 212 帧非合法 UTF-8，已忽略");
                        state.protocol_metrics.record_rejected(ProtocolKind::Hj212);
                        continue;
                    };
                    let now_ms = Utc::now().timestamp_millis();
                    match hj212::decode_frame(line, now_ms) {
                        Ok(frame) => {
                            let packet = frame.to_telemetry();
                            if let Err(e) = state.ingest_packet(packet).await {
                                warn!("HJ 212 报文入库失败(MN={}): {e}", frame.mn);
                                state.protocol_metrics.record_rejected(ProtocolKind::Hj212);
                                continue;
                            }
                            let ack = hj212::build_ack(&frame.qn, &frame.mn);
                            stream.write_all(ack.as_bytes()).await?;
                            stream.flush().await?;
                        }
                        Err(e) => {
                            warn!("HJ 212 帧校验或解码失败: {e}");
                            state.protocol_metrics.record_rejected(ProtocolKind::Hj212);
                        }
                    }
                }
            }
        }
    }

    Ok(())
}

/// 运行 SL 651-2014 TCP 网关服务，收到关闭信号后平滑停止监听。
pub async fn run_sl651_server(
    listener: TcpListener,
    state: Arc<AppState>,
    mut shutdown: watch::Receiver<bool>,
) {
    let addr = listener.local_addr().ok();
    info!("SL 651-2014 TCP 网关已启动: {:?}", addr);

    loop {
        tokio::select! {
            biased;
            res = shutdown.changed() => {
                if res.is_err() || *shutdown.borrow() {
                    info!("SL 651-2014 TCP 网关收到停机信号，停止接收新连接");
                    break;
                }
            }
            accepted = listener.accept() => {
                match accepted {
                    Ok((stream, peer)) => {
                        let st = Arc::clone(&state);
                        let sd = shutdown.clone();
                        tokio::spawn(async move {
                            if let Err(e) = handle_sl651_conn(stream, st, sd).await {
                                warn!("SL 651 连接({peer})处理异常: {e}");
                            }
                        });
                    }
                    Err(e) => {
                        warn!("SL 651 接收连接失败: {e}");
                    }
                }
            }
        }
    }
}

async fn handle_sl651_conn(
    mut stream: TcpStream,
    state: Arc<AppState>,
    mut shutdown: watch::Receiver<bool>,
) -> std::io::Result<()> {
    let mut buf = BytesMut::with_capacity(2048);
    let mut tmp = [0u8; 2048];

    loop {
        tokio::select! {
            biased;
            res = shutdown.changed() => {
                if res.is_err() || *shutdown.borrow() {
                    break;
                }
            }
            read_res = stream.read(&mut tmp) => {
                let n = read_res?;
                if n == 0 {
                    break;
                }
                if buf.len() + n > MAX_FRAME_BUF {
                    warn!("SL 651 连接缓冲区超限，清空并丢弃");
                    buf.clear();
                    state.protocol_metrics.record_rejected(ProtocolKind::Sl651);
                    continue;
                }
                buf.extend_from_slice(&tmp[..n]);

                while buf.len() >= 2 {
                    // 定位 0x7E 0x7E 帧头，丢弃前导噪声字节
                    let Some(start) = buf.windows(2).position(|w| w == [0x7E, 0x7E]) else {
                        if buf.last() == Some(&0x7E) {
                            let keep = buf.len() - 1;
                            buf.advance(keep);
                        } else {
                            buf.clear();
                        }
                        break;
                    };
                    if start > 0 {
                        buf.advance(start);
                    }
                    // 至少需要 14 字节才能解析长度字段与 STX
                    if buf.len() < 14 {
                        break;
                    }
                    if buf[13] != 0x02 {
                        warn!("SL 651 帧缺少 STX(0x02)，跳过当前帧头");
                        state.protocol_metrics.record_rejected(ProtocolKind::Sl651);
                        buf.advance(2);
                        continue;
                    }
                    let dir_len = u16::from_be_bytes([buf[11], buf[12]]);
                    let body_len = (dir_len & 0x0FFF) as usize;
                    let total_len = 14 + body_len + 1 + 2;
                    if total_len > MAX_FRAME_BUF {
                        warn!("SL 651 声明帧长超限({total_len})，跳过当前帧头");
                        state.protocol_metrics.record_rejected(ProtocolKind::Sl651);
                        buf.advance(2);
                        continue;
                    }
                    if buf.len() < total_len {
                        break;
                    }

                    let frame_bytes = buf.split_to(total_len);
                    let now_ms = Utc::now().timestamp_millis();
                    match sl651::decode_frame(&frame_bytes, now_ms) {
                        Ok(frame) => {
                            let packet = frame.to_telemetry();
                            if let Err(e) = state.ingest_packet(packet).await {
                                warn!("SL 651 报文入库失败(station={}): {e}", frame.station_id);
                                state.protocol_metrics.record_rejected(ProtocolKind::Sl651);
                                continue;
                            }
                            let ack = sl651::build_ack(
                                frame.center,
                                frame.station_bcd,
                                frame.password,
                                frame.func,
                            );
                            stream.write_all(&ack).await?;
                            stream.flush().await?;
                        }
                        Err(e) => {
                            warn!("SL 651 帧校验或解码失败: {e}");
                            state.protocol_metrics.record_rejected(ProtocolKind::Sl651);
                        }
                    }
                }
            }
        }
    }

    Ok(())
}

/// 仅在配置了 `IOT_MQTT_URL` 时启动后台 `rumqttc` 订阅任务。
pub fn spawn_mqtt_worker(
    config: &Config,
    state: Arc<AppState>,
    mut shutdown: watch::Receiver<bool>,
) -> Option<JoinHandle<()>> {
    let raw_url = config.mqtt_url.clone()?;
    let (host, port) = match parse_mqtt_url(&raw_url) {
        Ok(pair) => pair,
        Err(e) => {
            error!("MQTT 地址解析失败({raw_url}): {e}");
            return None;
        }
    };

    let mut opts = MqttOptions::new(config.mqtt_client_id.clone(), host.clone(), port);
    opts.set_keep_alive(Duration::from_secs(30));
    if let Some(user) = &config.mqtt_user {
        opts.set_credentials(user, config.mqtt_password.as_deref().unwrap_or(""));
    }

    let (client, mut eventloop) = AsyncClient::new(opts, 128);
    let state_clone = Arc::clone(&state);

    Some(tokio::spawn(async move {
        {
            let mut guard = state_clone.mqtt_client.write().await;
            *guard = Some(client.clone());
        }
        info!("MQTT 订阅器已启动，目标 broker: {host}:{port}");

        loop {
            tokio::select! {
                biased;
                res = shutdown.changed() => {
                    if res.is_err() || *shutdown.borrow() {
                        info!("MQTT 订阅器收到停机信号，正在断开连接");
                        let _ = client.disconnect().await;
                        state_clone.mqtt_connected.store(false, Ordering::Relaxed);
                        break;
                    }
                }
                event = eventloop.poll() => {
                    match event {
                        Ok(Event::Incoming(Packet::ConnAck(_))) => {
                            state_clone.mqtt_connected.store(true, Ordering::Relaxed);
                            info!("MQTT 已连接，正在订阅遥测与适配器心跳主题");
                            if let Err(e) = client
                                .subscribe("sw/v1/+/+/+/telemetry", QoS::AtLeastOnce)
                                .await
                            {
                                warn!("订阅遥测主题失败: {e}");
                            }
                            if let Err(e) = client
                                .subscribe("sw/v1/GROUP/adapter/+/heartbeat", QoS::AtLeastOnce)
                                .await
                            {
                                warn!("订阅适配器心跳主题失败: {e}");
                            }
                        }
                        Ok(Event::Incoming(Packet::Publish(publish))) => {
                            handle_mqtt_publish(&state_clone, &publish.topic, &publish.payload).await;
                        }
                        Ok(_) => {}
                        Err(e) => {
                            state_clone.mqtt_connected.store(false, Ordering::Relaxed);
                            warn!("MQTT 连接或轮询异常，2 秒后重试: {e}");
                            tokio::select! {
                                _ = tokio::time::sleep(Duration::from_secs(2)) => {}
                                res = shutdown.changed() => {
                                    if res.is_err() || *shutdown.borrow() {
                                        break;
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }))
}

async fn handle_mqtt_publish(state: &AppState, topic: &str, payload: &[u8]) {
    if let Some(adapter_name) = parse_adapter_topic(topic) {
        match parse_adapter_heartbeat(payload, &adapter_name) {
            Ok(hb) => {
                if let Err(e) = state
                    .hot_store
                    .touch_heartbeat(&hb.adapter, hb.sample_sec)
                    .await
                {
                    warn!("更新适配器心跳失败({}): {e}", hb.adapter);
                }
            }
            Err(e) => {
                warn!("解析适配器心跳失败({topic}): {e}");
            }
        }
        return;
    }

    if parse_telemetry_topic(topic).is_none() {
        return;
    }

    let now_ms = Utc::now().timestamp_millis();
    let mut nonce_info: Option<(String, String, i64)> = None;
    let verify_res = state.auth_cache.verify_telemetry(
        topic,
        payload,
        now_ms,
        state.config.auth_mode,
        |dev, nonce, exp_ms| {
            nonce_info = Some((dev.to_string(), nonce.to_string(), exp_ms));
            true
        },
    );
    if let Err(err) = verify_res {
        warn!("MQTT 遥测鉴权拒绝({topic}): {err}");
        state.protocol_metrics.record_rejected(ProtocolKind::Mqtt);
        return;
    }

    if let Some((dev, nonce, exp_ms)) = nonce_info {
        let ttl_secs = ((exp_ms.saturating_sub(now_ms)).max(1000) / 1000) as u64;
        match state.hot_store.claim_nonce(&dev, &nonce, ttl_secs).await {
            Ok(true) => {}
            Ok(false) => {
                state.record_extra_auth_rejected();
                state.protocol_metrics.record_rejected(ProtocolKind::Mqtt);
                warn!("MQTT 遥测重放拒绝({topic}): {}", AuthError::AuthReplay);
                return;
            }
            Err(e) => {
                state.protocol_metrics.record_rejected(ProtocolKind::Mqtt);
                warn!("MQTT nonce 查重失败({topic}): {e}");
                return;
            }
        }
    }

    match parse_telemetry_json(topic, payload, now_ms) {
        Ok(packet) => {
            if let Err(e) = state.ingest_packet(packet).await {
                warn!("MQTT 遥测入库失败({topic}): {e}");
                state.protocol_metrics.record_rejected(ProtocolKind::Mqtt);
            }
        }
        Err(e) => {
            warn!("MQTT 遥测 JSON 解析失败({topic}): {e}");
            state.protocol_metrics.record_rejected(ProtocolKind::Mqtt);
        }
    }
}
