//! 物联网平台服务端配置（从环境变量加载）。

use std::env;

use sw_iot_core::AuthMode;
use url::Url;

/// 默认 HTTP 服务监听地址。
pub const DEFAULT_HTTP_ADDR: &str = "0.0.0.0:8090";
/// 默认 HJ 212-2017 TCP 监听地址。
pub const DEFAULT_HJ212_ADDR: &str = "0.0.0.0:2120";
/// 默认 SL 651-2014 TCP 监听地址。
pub const DEFAULT_SL651_ADDR: &str = "0.0.0.0:6510";
/// 默认 MQTT 客户端标识。
pub const DEFAULT_MQTT_CLIENT_ID: &str = "sw-iot-platform";

/// 服务端运行时配置。
#[derive(Debug, Clone)]
pub struct Config {
    pub http_addr: String,
    pub hj212_addr: Option<String>,
    pub sl651_addr: Option<String>,
    pub redis_url: Option<String>,
    pub mysql_url: Option<String>,
    pub mqtt_url: Option<String>,
    pub mqtt_user: Option<String>,
    pub mqtt_password: Option<String>,
    pub mqtt_client_id: String,
    pub internal_token: Option<String>,
    pub auth_mode: AuthMode,
}

impl Default for Config {
    fn default() -> Self {
        Self {
            http_addr: DEFAULT_HTTP_ADDR.to_string(),
            hj212_addr: Some(DEFAULT_HJ212_ADDR.to_string()),
            sl651_addr: Some(DEFAULT_SL651_ADDR.to_string()),
            redis_url: None,
            mysql_url: None,
            mqtt_url: None,
            mqtt_user: None,
            mqtt_password: None,
            mqtt_client_id: DEFAULT_MQTT_CLIENT_ID.to_string(),
            internal_token: None,
            auth_mode: AuthMode::Enforce,
        }
    }
}

impl Config {
    /// 从当前进程环境变量加载配置。
    pub fn from_env() -> Self {
        let http_addr = env_non_empty("IOT_HTTP_ADDR").unwrap_or_else(|| DEFAULT_HTTP_ADDR.into());
        let hj212_addr = parse_optional_addr(env::var("IOT_HJ212_ADDR").ok(), DEFAULT_HJ212_ADDR);
        let sl651_addr = parse_optional_addr(env::var("IOT_SL651_ADDR").ok(), DEFAULT_SL651_ADDR);
        let redis_url = env_non_empty("IOT_REDIS_URL");
        let mysql_url = env_non_empty("IOT_MYSQL_URL");
        let mqtt_url = env_non_empty("IOT_MQTT_URL");
        let mqtt_user = env_non_empty("IOT_MQTT_USER");
        let mqtt_password = env_non_empty("IOT_MQTT_PASSWORD");
        let mqtt_client_id =
            env_non_empty("IOT_MQTT_CLIENT_ID").unwrap_or_else(|| DEFAULT_MQTT_CLIENT_ID.into());
        let internal_token = env_non_empty("IOT_INTERNAL_TOKEN");
        let auth_mode = env::var("IOT_AUTH_MODE")
            .ok()
            .map(|v| AuthMode::from_env_str(&v))
            .unwrap_or(AuthMode::Enforce);

        Self {
            http_addr,
            hj212_addr,
            sl651_addr,
            redis_url,
            mysql_url,
            mqtt_url,
            mqtt_user,
            mqtt_password,
            mqtt_client_id,
            internal_token,
            auth_mode,
        }
    }
}

fn env_non_empty(key: &str) -> Option<String> {
    env::var(key).ok().and_then(|v| {
        let trimmed = v.trim();
        if trimmed.is_empty() {
            None
        } else {
            Some(trimmed.to_string())
        }
    })
}

/// 解析可选 TCP 监听地址：未设置时使用默认值；设置为 `"disabled"` 或空串时跳过。
pub fn parse_optional_addr(raw: Option<String>, default: &str) -> Option<String> {
    match raw {
        None => Some(default.to_string()),
        Some(v) => {
            let trimmed = v.trim();
            if trimmed.is_empty() || trimmed.eq_ignore_ascii_case("disabled") {
                None
            } else {
                Some(trimmed.to_string())
            }
        }
    }
}

/// 解析 `mqtt://host:port`（或 `host:port`）地址为 `(host, port)`。
pub fn parse_mqtt_url(raw: &str) -> Result<(String, u16), String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Err("MQTT URL 不能为空".to_string());
    }
    let normalized = if trimmed.contains("://") {
        trimmed.to_string()
    } else {
        format!("mqtt://{trimmed}")
    };
    let parsed = Url::parse(&normalized).map_err(|e| format!("MQTT URL 格式非法: {e}"))?;
    let host = parsed
        .host_str()
        .ok_or_else(|| "MQTT URL 缺少主机名".to_string())?
        .to_string();
    let default_port = if parsed.scheme().eq_ignore_ascii_case("mqtts") {
        8883
    } else {
        1883
    };
    let port = parsed.port().unwrap_or(default_port);
    Ok((host, port))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_optional_addr_handles_disabled_and_empty() {
        assert_eq!(
            parse_optional_addr(None, "0.0.0.0:2120"),
            Some("0.0.0.0:2120".into())
        );
        assert_eq!(parse_optional_addr(Some("".into()), "0.0.0.0:2120"), None);
        assert_eq!(
            parse_optional_addr(Some("disabled".into()), "0.0.0.0:2120"),
            None
        );
        assert_eq!(
            parse_optional_addr(Some(" DISABLED ".into()), "0.0.0.0:2120"),
            None
        );
        assert_eq!(
            parse_optional_addr(Some("127.0.0.1:9999".into()), "0.0.0.0:2120"),
            Some("127.0.0.1:9999".into())
        );
    }

    #[test]
    fn parse_mqtt_url_supports_schemes_and_defaults() {
        assert_eq!(
            parse_mqtt_url("mqtt://127.0.0.1:1883").unwrap(),
            ("127.0.0.1".into(), 1883)
        );
        assert_eq!(
            parse_mqtt_url("mqtt://broker.local").unwrap(),
            ("broker.local".into(), 1883)
        );
        assert_eq!(
            parse_mqtt_url("mqtts://broker.local").unwrap(),
            ("broker.local".into(), 8883)
        );
        assert_eq!(
            parse_mqtt_url("10.0.0.5:11883").unwrap(),
            ("10.0.0.5".into(), 11883)
        );
        assert!(parse_mqtt_url("   ").is_err());
    }
}
