//! `sw-iot-server` 端到端集成测试（HTTP 探针/鉴权/管理接口 + HJ 212 TCP + SL 651 TCP + 全链路闭环）。

use std::sync::Arc;
use std::time::Duration;

use chrono::Utc;
use serde_json::{json, Value};
use sw_iot_core::{derive_key_verifier, sign_telemetry, AuthMode, DeviceMeta};
use sw_iot_protocols::{hj212, sl651};
use sw_iot_server::{build_router, run_hj212_server, run_sl651_server, AppState, Config};
use sw_iot_storage::{IngestPipeline, MemoryHotStore, NoopSink};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::watch;

const TEST_TOKEN: &str = "t54-secret-internal-token";
const TEST_KEY_HEX: &str = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f";

struct TestEnv {
    http_addr: String,
    hj212_addr: String,
    sl651_addr: String,
    state: Arc<AppState>,
    shutdown_tx: watch::Sender<bool>,
    pipeline_handle: sw_iot_storage::PipelineHandle,
    tasks: Vec<tokio::task::JoinHandle<()>>,
}

impl TestEnv {
    async fn start(auth_mode: AuthMode) -> Self {
        let config = Config {
            http_addr: "127.0.0.1:0".to_string(),
            hj212_addr: Some("127.0.0.1:0".to_string()),
            sl651_addr: Some("127.0.0.1:0".to_string()),
            internal_token: Some(TEST_TOKEN.to_string()),
            auth_mode,
            ..Config::default()
        };

        let hot_store = Arc::new(MemoryHotStore::new());
        let (pipeline, pipeline_handle) = IngestPipeline::start_with_config(
            Arc::new(NoopSink),
            256,
            16,
            Duration::from_millis(50),
        );
        let state = AppState::new(config, hot_store, pipeline, None);
        let (shutdown_tx, shutdown_rx) = watch::channel(false);

        let http_listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let http_addr = http_listener.local_addr().unwrap().to_string();
        let hj212_listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let hj212_addr = hj212_listener.local_addr().unwrap().to_string();
        let sl651_listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let sl651_addr = sl651_listener.local_addr().unwrap().to_string();

        let router = build_router(Arc::clone(&state));
        let mut http_sd = shutdown_rx.clone();
        let http_task = tokio::spawn(async move {
            axum::serve(http_listener, router)
                .with_graceful_shutdown(async move {
                    let _ = http_sd.changed().await;
                })
                .await
                .unwrap();
        });

        let hj_task = tokio::spawn(run_hj212_server(
            hj212_listener,
            Arc::clone(&state),
            shutdown_rx.clone(),
        ));
        let sl_task = tokio::spawn(run_sl651_server(
            sl651_listener,
            Arc::clone(&state),
            shutdown_rx,
        ));

        Self {
            http_addr,
            hj212_addr,
            sl651_addr,
            state,
            shutdown_tx,
            pipeline_handle,
            tasks: vec![http_task, hj_task, sl_task],
        }
    }

    async fn shutdown(self) {
        let _ = self.shutdown_tx.send(true);
        for task in self.tasks {
            let _ = task.await;
        }
        self.pipeline_handle.shutdown().await;
    }
}

async fn http_request(
    addr: &str,
    method: &str,
    path: &str,
    headers: &[(&str, &str)],
    body: Option<&str>,
) -> (u16, String, String) {
    let mut stream = TcpStream::connect(addr).await.unwrap();
    let payload = body.unwrap_or("");
    let mut req = format!(
        "{method} {path} HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n"
    );
    for (k, v) in headers {
        req.push_str(&format!("{k}: {v}\r\n"));
    }
    if body.is_some() {
        req.push_str("Content-Type: application/json\r\n");
        req.push_str(&format!("Content-Length: {}\r\n", payload.len()));
    }
    req.push_str("\r\n");
    req.push_str(payload);

    stream.write_all(req.as_bytes()).await.unwrap();
    stream.flush().await.unwrap();

    let mut resp_bytes = Vec::new();
    stream.read_to_end(&mut resp_bytes).await.unwrap();
    let raw = String::from_utf8(resp_bytes).unwrap();
    let (head, body_out) = raw.split_once("\r\n\r\n").unwrap();
    let status_line = head.lines().next().unwrap();
    let status_code: u16 = status_line.split_whitespace().nth(1).unwrap().parse().unwrap();
    (status_code, head.to_string(), body_out.to_string())
}

fn build_hj212_frame(data: &str) -> String {
    let crc = hj212::crc16_hj212(data.as_bytes());
    format!("##{:04}{data}{crc:04X}\r\n", data.len())
}

fn build_sl651_uplink(station_bcd: [u8; 5], func: u8, body: &[u8]) -> Vec<u8> {
    let mut frame = Vec::with_capacity(17 + body.len());
    frame.extend_from_slice(&[0x7E, 0x7E, 0x01]);
    frame.extend_from_slice(&station_bcd);
    frame.extend_from_slice(&[0x12, 0x34]);
    frame.push(func);
    frame.extend_from_slice(&(body.len() as u16).to_be_bytes());
    frame.push(0x02); // STX
    frame.extend_from_slice(body);
    frame.push(0x03); // ETX
    let crc = sl651::crc16_modbus(&frame);
    frame.extend_from_slice(&crc.to_be_bytes());
    frame
}

#[tokio::test]
async fn e2e_probes_auth_hj212_sl651_desired_and_commands() {
    let env = TestEnv::start(AuthMode::Compat).await;

    // 1. /healthz 与 /readyz
    let (st, _, body) = http_request(&env.http_addr, "GET", "/healthz", &[], None).await;
    assert_eq!(st, 200);
    let v: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(v["code"], 0);
    assert_eq!(v["data"]["status"], "ok");
    assert_eq!(v["data"]["service"], "sw-iot-platform");

    let (st, _, body) = http_request(&env.http_addr, "GET", "/readyz", &[], None).await;
    assert_eq!(st, 200);
    let v: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(v["data"]["storeMode"], "memory");
    assert_eq!(v["data"]["mysqlConnected"], false);

    // 2. /internal/v1/* 缺令牌或错令牌返回 401，正确令牌返回 200
    let (st, _, _) = http_request(&env.http_addr, "GET", "/internal/v1/status", &[], None).await;
    assert_eq!(st, 401);
    let (st, _, _) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/status",
        &[("X-Internal-Token", "wrong-token")],
        None,
    )
    .await;
    assert_eq!(st, 401);
    let (st, _, body) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/status",
        &[("X-Internal-Token", TEST_TOKEN)],
        None,
    )
    .await;
    assert_eq!(st, 200);
    let status: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(status["mode"], "rust-iot-platform");
    assert_eq!(status["storeMode"], "memory");
    assert_eq!(status["mysqlConnected"], false);
    assert_eq!(status["mqttConnected"], false);

    // 不存在的影子应返回 404
    let (st, _, _) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/devices/NO-SUCH/shadow",
        &[("X-Internal-Token", TEST_TOKEN)],
        None,
    )
    .await;
    assert_eq!(st, 404);

    // 3. HJ 212-2017 TCP 网关端到端（先发错 CRC 再发合法水质帧）
    {
        let mut tcp = TcpStream::connect(&env.hj212_addr).await.unwrap();
        let bad_data =
            "QN=20261220120000000;ST=32;CN=2011;PW=123456;MN=MN-BAD;Flag=5;CP=&&w01018-Rtd=1.0&&";
        let mut bad_frame = build_hj212_frame(bad_data);
        let len = bad_frame.len();
        bad_frame.replace_range(len - 6..len - 2, "DEAD");
        tcp.write_all(bad_frame.as_bytes()).await.unwrap();
        tcp.flush().await.unwrap();

        let data = "QN=20261220120000001;ST=32;CN=2011;PW=123456;MN=MN-WQ-E2E;Flag=5;\
CP=&&DataTime=20261220120000;w01018-Rtd=26.4;w21003-Rtd=1.15;w21001-Rtd=9.8;w21011-Rtd=0.22&&";
        let frame = build_hj212_frame(data);
        tcp.write_all(frame.as_bytes()).await.unwrap();
        tcp.flush().await.unwrap();

        let mut ack_buf = [0u8; 256];
        let n = tokio::time::timeout(Duration::from_secs(2), tcp.read(&mut ack_buf))
            .await
            .expect("应收到 HJ 212 ACK 帧")
            .unwrap();
        let ack = std::str::from_utf8(&ack_buf[..n]).unwrap();
        assert!(ack.contains("CN=9014"), "应答帧必须包含 CN=9014，实际: {ack}");
        let parsed_ack = hj212::decode_frame(ack, 0).expect("HJ 212 ACK 校验应合法");
        assert_eq!(parsed_ack.qn, "20261220120000001");
        assert_eq!(parsed_ack.mn, "MN-WQ-E2E");
    }

    // 校验错误帧未入库、合法帧已入热影子
    let (st, _, _) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/devices/MN-BAD/shadow",
        &[("X-Internal-Token", TEST_TOKEN)],
        None,
    )
    .await;
    assert_eq!(st, 404);

    let (st, _, body) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/devices/MN-WQ-E2E/shadow",
        &[("X-Internal-Token", TEST_TOKEN)],
        None,
    )
    .await;
    assert_eq!(st, 200);
    let shadow: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(shadow["reported"]["cod_out"], 26.4);
    assert_eq!(shadow["reported"]["nh3_out"], 1.15);
    assert_eq!(shadow["reported"]["tn_out"], 9.8);
    assert_eq!(shadow["reported"]["tp_out"], 0.22);
    assert_eq!(shadow["protocol"], "hj212");

    // 4. SL 651-2014 TCP 网关端到端（分片发送测试半包重组）
    {
        let mut tcp = TcpStream::connect(&env.sl651_addr).await.unwrap();
        let mut body = Vec::new();
        body.extend_from_slice(&[0xF1, 0xF1, 0x26, 0x12, 0x20, 0x12, 0x00, 0x00]);
        // 水位 0x39：3 字节 12.345m
        body.extend_from_slice(&[0x39, (3 << 3) | 3, 0x01, 0x23, 0x45]);
        // 瞬时降水量 0x20：2 字节 15.6mm
        body.extend_from_slice(&[0x20, (2 << 3) | 1, 0x01, 0x56]);
        // 累计降水量 0x26：2 字节 48.2mm
        body.extend_from_slice(&[0x26, (2 << 3) | 1, 0x04, 0x82]);
        let station_bcd = [0x00, 0x11, 0x22, 0x33, 0x44];
        let raw_frame = build_sl651_uplink(station_bcd, 0x32, &body);

        // 分两段发送模拟半包
        tcp.write_all(&raw_frame[..10]).await.unwrap();
        tcp.flush().await.unwrap();
        tokio::time::sleep(Duration::from_millis(15)).await;
        tcp.write_all(&raw_frame[10..]).await.unwrap();
        tcp.flush().await.unwrap();

        let mut ack_buf = [0u8; 64];
        let n = tokio::time::timeout(Duration::from_secs(2), tcp.read(&mut ack_buf))
            .await
            .expect("应收到 SL 651 ACK 帧")
            .unwrap();
        let parsed_ack = sl651::decode_frame(&ack_buf[..n], 0).expect("SL 651 ACK 帧 CRC 应合法");
        assert_eq!(parsed_ack.station_id, "0011223344");
        assert_eq!(parsed_ack.direction, 0x08);
        assert_eq!(parsed_ack.func, 0x32);
    }

    let (st, _, body) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/devices/0011223344/shadow",
        &[("X-Internal-Token", TEST_TOKEN)],
        None,
    )
    .await;
    assert_eq!(st, 200);
    let shadow: Value = serde_json::from_str(&body).unwrap();
    assert!((shadow["reported"]["water_level"].as_f64().unwrap() - 12.345).abs() < 1e-6);
    assert!((shadow["reported"]["rain_inst"].as_f64().unwrap() - 15.6).abs() < 1e-6);
    assert!((shadow["reported"]["rain_total"].as_f64().unwrap() - 48.2).abs() < 1e-6);
    assert_eq!(shadow["protocol"], "sl651");

    // 5. POST /ingest/v1/http（compat 模式无签名批量上报）
    let now_ms = Utc::now().timestamp_millis();
    let http_batch = json!({
        "source": "edge-test",
        "items": [{
            "plantCode": "P01",
            "productKey": "pump",
            "deviceCode": "DEV-HTTP-01",
            "ts": now_ms,
            "props": {"flow": 32.5, "pressure": 0.42}
        }]
    })
    .to_string();
    let (st, _, body) = http_request(
        &env.http_addr,
        "POST",
        "/ingest/v1/http",
        &[],
        Some(&http_batch),
    )
    .await;
    assert_eq!(st, 200);
    let resp: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(resp["accepted"], 1);
    assert_eq!(resp["samples"], 2);
    assert_eq!(resp["results"][0]["quality"]["flow"], 0);

    // 6. PUT /internal/v1/devices/{code}/desired 合并更新期望值
    let desired_body = json!({"sampleSec": 30, "alarmLimit": {"flow": 80}}).to_string();
    let (st, _, body) = http_request(
        &env.http_addr,
        "PUT",
        "/internal/v1/devices/DEV-HTTP-01/desired",
        &[("X-Internal-Token", TEST_TOKEN)],
        Some(&desired_body),
    )
    .await;
    assert_eq!(st, 200);
    let updated: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(updated["desired_version"], 1);
    assert_eq!(updated["desired"]["sampleSec"], 30);
    assert_eq!(updated["reported"]["flow"], 32.5);

    // 7. POST /internal/v1/commands 对齐 Go 载荷并同步影子
    let cmd_body = json!({
        "command_id": "cmd-e2e-001",
        "order_id": "ord-1",
        "source": "dispatch",
        "plant_id": 1,
        "plant_code": "P01",
        "target_type": "pump",
        "target_id": 10,
        "target_name": "1号供水泵",
        "product_key": "pump",
        "device_code": "DEV-HTTP-01",
        "point_code": "freq",
        "action": "set_freq",
        "parameters": {"value": 45.0},
        "issued_by": "ops",
        "issued_at": "2026-12-20T12:00:00Z",
        "timeout_seconds": 30
    })
    .to_string();
    let (st, _, body) = http_request(
        &env.http_addr,
        "POST",
        "/internal/v1/commands",
        &[("X-Internal-Token", TEST_TOKEN)],
        Some(&cmd_body),
    )
    .await;
    assert_eq!(st, 200);
    let cmd_resp: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(cmd_resp["commandId"], "cmd-e2e-001");
    assert_eq!(cmd_resp["status"], "accepted");
    assert_eq!(cmd_resp["channel"], "shadow");

    let (st, _, body) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/devices/DEV-HTTP-01/shadow",
        &[("X-Internal-Token", TEST_TOKEN)],
        None,
    )
    .await;
    assert_eq!(st, 200);
    let shadow_after: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(shadow_after["desired"]["freq"], 45.0);
    assert_eq!(
        shadow_after["desired"]["lastCommand"]["commandId"],
        "cmd-e2e-001"
    );

    // 8. /metrics 暴露标准 Prometheus 指标与真实计数
    let (st, headers, body) = http_request(&env.http_addr, "GET", "/metrics", &[], None).await;
    assert_eq!(st, 200);
    assert!(headers.to_ascii_lowercase().contains("text/plain"));
    assert!(body.contains("sw_iot_ingest_total{protocol=\"hj212\"} 1"));
    assert!(body.contains("sw_iot_ingest_total{protocol=\"sl651\"} 1"));
    assert!(body.contains("sw_iot_ingest_total{protocol=\"http\"} 1"));
    assert!(body.contains("sw_iot_dropped_total 0"));
    assert!(body.contains("sw_iot_auth_rejected_total 2"));
    assert!(body.contains("sw_iot_shadow_count 3"));
    assert!(body.contains("sw_iot_stream_total 3"));
    assert!(body.contains("sw_iot_replay_rejected_total 0"));

    // 9. /internal/v1/status 统计对齐
    let (st, _, body) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/status",
        &[("X-Internal-Token", TEST_TOKEN)],
        None,
    )
    .await;
    assert_eq!(st, 200);
    let status: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(status["shadowCount"], 3);
    assert_eq!(status["streamTotal"], 3);
    assert_eq!(status["protocols"]["hj212"]["ingest"], 1);
    assert_eq!(status["protocols"]["hj212"]["rejected"], 1);
    assert_eq!(status["protocols"]["sl651"]["ingest"], 1);
    assert_eq!(status["protocols"]["http"]["ingest"], 1);

    let pipeline = Arc::clone(&env.state.pipeline);
    env.shutdown().await;
    assert_eq!(pipeline.flushed_total(), 3);
    assert_eq!(pipeline.dropped_total(), 0);
}

#[tokio::test]
async fn http_ingest_enforce_mode_hmac_and_replay_protection() {
    let env = TestEnv::start(AuthMode::Enforce).await;
    let code = "DEV-AUTH-01";
    let topic = "sw/v1/P01/pump/DEV-AUTH-01/telemetry";
    let verifier = derive_key_verifier(code, TEST_KEY_HEX).unwrap();
    env.state
        .auth_cache
        .insert(
            DeviceMeta {
                plant_id: 1,
                plant_code: "P01".to_string(),
                product_key: "pump".to_string(),
                iot_code: code.to_string(),
                secret_hash: verifier,
                sample_sec: 60,
            },
            TEST_KEY_HEX.to_string(),
        )
        .unwrap();

    let now_ms = Utc::now().timestamp_millis();

    // 1. 无签名在 enforce 模式下被拒（401）
    let unsigned = json!({
        "plantCode": "P01",
        "productKey": "pump",
        "deviceCode": code,
        "ts": now_ms,
        "props": {"flow": 10.0}
    })
    .to_string();
    let (st, _, _) =
        http_request(&env.http_addr, "POST", "/ingest/v1/http", &[], Some(&unsigned)).await;
    assert_eq!(st, 401);

    // 2. 错误签名被拒（401）
    let bad_sig = json!({
        "plantCode": "P01",
        "productKey": "pump",
        "deviceCode": code,
        "ts": now_ms,
        "props": {"flow": 10.0},
        "auth": {"ts": now_ms, "nonce": "n-bad", "sig": "a".repeat(64)}
    })
    .to_string();
    let (st, _, _) =
        http_request(&env.http_addr, "POST", "/ingest/v1/http", &[], Some(&bad_sig)).await;
    assert_eq!(st, 401);

    // 3. 合法 HMAC 签名通过（200）
    let unsigned_val = json!({
        "plantCode": "P01",
        "productKey": "pump",
        "deviceCode": code,
        "ts": now_ms,
        "props": {"flow": 18.8}
    });
    let sig = sign_telemetry(
        TEST_KEY_HEX,
        topic,
        &serde_json::to_vec(&unsigned_val).unwrap(),
        now_ms,
        "n-ok-1",
    )
    .unwrap();
    let mut signed_obj = unsigned_val.as_object().unwrap().clone();
    signed_obj.insert(
        "auth".to_string(),
        json!({"ts": now_ms, "nonce": "n-ok-1", "sig": sig}),
    );
    let signed_body = serde_json::to_string(&signed_obj).unwrap();

    let (st, _, body) = http_request(
        &env.http_addr,
        "POST",
        "/ingest/v1/http",
        &[],
        Some(&signed_body),
    )
    .await;
    assert_eq!(st, 200);
    let ok_resp: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(ok_resp["accepted"], 1);
    assert_eq!(ok_resp["results"][0]["quality"]["flow"], 0);

    // 4. 同一 nonce 重放被拒（401）并累计 replayRejected
    let (st, _, _) = http_request(
        &env.http_addr,
        "POST",
        "/ingest/v1/http",
        &[],
        Some(&signed_body),
    )
    .await;
    assert_eq!(st, 401);

    let (st, _, body) = http_request(
        &env.http_addr,
        "GET",
        "/internal/v1/status",
        &[("X-Internal-Token", TEST_TOKEN)],
        None,
    )
    .await;
    assert_eq!(st, 200);
    let status: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(status["replayRejected"], 1);
    assert_eq!(status["protocols"]["http"]["ingest"], 1);
    assert_eq!(status["protocols"]["http"]["rejected"], 3);

    env.shutdown().await;
}
