// gw-mqtt-test 直连边缘 EMQX，向网关主题发送控制命令，模拟“覆盖 / 非覆盖”两种场景。
//
// 它不经过 rbEdgeServer 的 dispatcher，也不修改任何服务端代码：
//   - overwrite：两条同设备命令紧挨着发（默认 300ms，可设 0），观察第一条是否无回执、第二条是否双回执；
//   - safe：等第一条回执后再发第二条，观察两条是否各自只有一次回执。
//
// 安全默认：不带 -confirm 只打印计划，不连接、不发送。
package main

import (
	"crypto/cipher"
	"crypto/des"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

const (
	desKey = "d16dN3^7"
	desIV  = "895A7219"
)

type config struct {
	broker         string
	username       string
	password       string
	usernameEnc    string
	passwordEnc    string
	clientID       string
	gateway        string
	device         string
	property       string
	deviceB        string
	propertyB      string
	valueA         string
	valueB         string
	mode           string
	interval       time.Duration
	ackWait        time.Duration
	wait           time.Duration
	between        time.Duration
	connectTimeout time.Duration
	publishTimeout time.Duration
	qos            int
	pubTopic       string
	subTopic       string
	confirm        bool
	verbose        bool
}

func main() {
	cfg, err := parseFlags()
	if err != nil {
		fmt.Fprintln(os.Stderr, "参数错误:", err)
		os.Exit(2)
	}

	username, err := resolveSecret(cfg.username, cfg.usernameEnc, "GW_MQTT_USERNAME", "GW_MQTT_USERNAME_ENC")
	if err != nil {
		fmt.Fprintln(os.Stderr, "解析 username 失败:", err)
		os.Exit(2)
	}
	password, err := resolveSecret(cfg.password, cfg.passwordEnc, "GW_MQTT_PASSWORD", "GW_MQTT_PASSWORD_ENC")
	if err != nil {
		fmt.Fprintln(os.Stderr, "解析 password 失败:", err)
		os.Exit(2)
	}
	if cfg.clientID == "" {
		cfg.clientID = fmt.Sprintf("gw-mqtt-test-%d", time.Now().UnixNano())
	}
	if cfg.pubTopic == "" {
		cfg.pubTopic = fmt.Sprintf("v1/gateway/%s/attributes", cfg.gateway)
	}
	if cfg.subTopic == "" {
		cfg.subTopic = fmt.Sprintf("v1/gateway/%s/attributes/response", cfg.gateway)
	}

	r := &runner{
		cfg:      cfg,
		username: username,
		password: password,
		col:      newCollector(),
	}
	r.printPlan()

	if !cfg.confirm {
		fmt.Println()
		fmt.Println("dry-run：未连接、未发送。确认无误后加 -confirm。")
		return
	}

	if err := r.run(); err != nil {
		fmt.Fprintln(os.Stderr, "执行失败:", err)
		os.Exit(1)
	}
	os.Exit(r.exitCode)
}

func parseFlags() (config, error) {
	var cfg config
	flag.StringVar(&cfg.broker, "broker", "192.168.0.77:1883", "EMQX 地址，host:port")
	flag.StringVar(&cfg.username, "username", "", "MQTT 明文用户名；也可用 -username-enc 或环境变量")
	flag.StringVar(&cfg.password, "password", "", "MQTT 明文密码；也可用 -password-enc 或环境变量")
	flag.StringVar(&cfg.usernameEnc, "username-enc", "", "配置里的 base64/DES 加密用户名")
	flag.StringVar(&cfg.passwordEnc, "password-enc", "", "配置里的 base64/DES 加密密码")
	flag.StringVar(&cfg.clientID, "client-id", "", "MQTT clientId；默认自动生成")
	flag.StringVar(&cfg.gateway, "gateway", "CE18ADB08289", "网关 clientid，用于拼 v1/gateway/<gateway>/attributes")
	flag.StringVar(&cfg.device, "device", "C14482010373", "目标设备 ID（网关 payload 里的 device；不是 VD 显示名）")
	flag.StringVar(&cfg.property, "property", "powerstate_3", "控制属性名")
	flag.StringVar(&cfg.deviceB, "device-b", "", "cross 模式第二台设备 ID")
	flag.StringVar(&cfg.propertyB, "property-b", "powerstate", "cross 模式第二台设备属性")
	flag.StringVar(&cfg.valueA, "value-a", "1", "第一条命令的属性值")
	flag.StringVar(&cfg.valueB, "value-b", "0", "第二条命令的属性值")
	flag.StringVar(&cfg.mode, "mode", "overwrite", "overwrite | safe | both")
	flag.DurationVar(&cfg.interval, "interval", 300*time.Millisecond, "overwrite 模式两条命令的间隔；0 表示紧挨着发")
	flag.DurationVar(&cfg.ackWait, "ack-wait", 3*time.Second, "safe 模式等第一条 ack 的上限")
	flag.DurationVar(&cfg.wait, "wait", 8*time.Second, "最后一条命令后等待回执的时间")
	flag.DurationVar(&cfg.between, "between", 2*time.Second, "both 模式两个场景之间的间隔")
	flag.DurationVar(&cfg.connectTimeout, "connect-timeout", 5*time.Second, "MQTT 连接超时")
	flag.DurationVar(&cfg.publishTimeout, "publish-timeout", 5*time.Second, "单条 publish 超时")
	flag.IntVar(&cfg.qos, "qos", 1, "MQTT QoS，0 或 1")
	flag.StringVar(&cfg.pubTopic, "pub-topic", "", "覆盖下行 topic；默认 v1/gateway/<gateway>/attributes")
	flag.StringVar(&cfg.subTopic, "sub-topic", "", "覆盖回执 topic；默认 v1/gateway/<gateway>/attributes/response")
	flag.BoolVar(&cfg.confirm, "confirm", false, "真正连接并发送；不加则只打印计划")
	flag.BoolVar(&cfg.verbose, "verbose", true, "打印每条回执")
	flag.Parse()

	switch cfg.mode {
	case "overwrite", "safe", "both", "cross":
	default:
		return cfg, fmt.Errorf("mode 必须是 overwrite/safe/both/cross，当前 %q", cfg.mode)
	}
	if cfg.mode == "cross" && strings.TrimSpace(cfg.deviceB) == "" {
		return cfg, fmt.Errorf("cross 模式必须提供 -device-b")
	}
	if cfg.qos != 0 && cfg.qos != 1 {
		return cfg, fmt.Errorf("qos 只能是 0 或 1，当前 %d", cfg.qos)
	}
	if strings.TrimSpace(cfg.broker) == "" || strings.TrimSpace(cfg.gateway) == "" ||
		strings.TrimSpace(cfg.device) == "" || strings.TrimSpace(cfg.property) == "" {
		return cfg, fmt.Errorf("broker/gateway/device/property 不能为空")
	}
	return cfg, nil
}

// resolveSecret 优先明文，其次配置里的加密值，最后环境变量。
func resolveSecret(plain, enc, plainEnv, encEnv string) (string, error) {
	if plain == "" {
		plain = os.Getenv(plainEnv)
	}
	if plain != "" {
		return plain, nil
	}
	if enc == "" {
		enc = os.Getenv(encEnv)
	}
	if enc == "" {
		return "", nil
	}
	return decryptDESCBC(enc)
}

// decryptDESCBC 对齐 rbEdgeServer/utils/des.go：base64(DES-CBC(PKCS5))。
func decryptDESCBC(encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", fmt.Errorf("base64 解码失败: %w", err)
	}
	block, err := des.NewCipher([]byte(desKey))
	if err != nil {
		return "", fmt.Errorf("DES 初始化失败: %w", err)
	}
	if len(raw) == 0 || len(raw)%block.BlockSize() != 0 {
		return "", fmt.Errorf("密文长度非法: %d", len(raw))
	}
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, []byte(desIV)).CryptBlocks(out, raw)

	pad := int(out[len(out)-1])
	if pad <= 0 || pad > block.BlockSize() || pad > len(out) {
		return "", fmt.Errorf("PKCS5 填充非法: %d", pad)
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return "", fmt.Errorf("PKCS5 填充字节不一致")
		}
	}
	return string(out[:len(out)-pad]), nil
}

type runner struct {
	cfg      config
	username string
	password string
	start    time.Time
	client   mqtt.Client
	col      *collector
	exitCode int
}

func (r *runner) printPlan() {
	fmt.Println("== gw-mqtt-test ==")
	fmt.Printf("broker      : %s\n", r.cfg.broker)
	fmt.Printf("clientId    : %s\n", r.cfg.clientID)
	fmt.Printf("gateway     : %s\n", r.cfg.gateway)
	fmt.Printf("pub topic   : %s\n", r.cfg.pubTopic)
	fmt.Printf("sub topic   : %s\n", r.cfg.subTopic)
	fmt.Printf("device      : %s\n", r.cfg.device)
	fmt.Printf("property    : %s\n", r.cfg.property)
	if r.cfg.mode == "cross" {
		fmt.Printf("device B    : %s\n", r.cfg.deviceB)
		fmt.Printf("property B  : %s\n", r.cfg.propertyB)
	}
	fmt.Printf("values      : A=%s B=%s\n", r.cfg.valueA, r.cfg.valueB)
	fmt.Printf("mode        : %s\n", r.cfg.mode)
	fmt.Printf("interval    : %v\n", r.cfg.interval)
	fmt.Printf("ack-wait    : %v\n", r.cfg.ackWait)
	fmt.Printf("wait        : %v\n", r.cfg.wait)
	fmt.Printf("qos         : %d\n", r.cfg.qos)
	fmt.Printf("username    : %s\n", mask(r.username))
	fmt.Printf("password    : %s\n", mask(r.password))
}

func mask(s string) string {
	if s == "" {
		return "(empty)"
	}
	return "(set)"
}

func (r *runner) run() error {
	r.start = time.Now()
	if err := r.connect(); err != nil {
		return err
	}
	defer r.client.Disconnect(250)

	if err := r.subscribe(); err != nil {
		return err
	}

	switch r.cfg.mode {
	case "overwrite":
		return r.runOverwrite()
	case "safe":
		return r.runSafe()
	case "cross":
		return r.runCross()
	case "both":
		if err := r.runOverwrite(); err != nil {
			return err
		}
		time.Sleep(r.cfg.between)
		return r.runSafe()
	default:
		return fmt.Errorf("未知 mode %q", r.cfg.mode)
	}
}

func (r *runner) connect() error {
	opts := mqtt.NewClientOptions()
	opts.AddBroker("tcp://" + r.cfg.broker)
	opts.SetClientID(r.cfg.clientID)
	if r.username != "" {
		opts.SetUsername(r.username)
	}
	if r.password != "" {
		opts.SetPassword(r.password)
	}
	opts.SetConnectTimeout(r.cfg.connectTimeout)
	opts.SetKeepAlive(30 * time.Second)
	opts.SetPingTimeout(10 * time.Second)
	opts.SetAutoReconnect(false)
	opts.SetConnectRetry(false)
	opts.SetCleanSession(true)
	opts.SetOrderMatters(false)

	r.client = mqtt.NewClient(opts)
	token := r.client.Connect()
	if !token.WaitTimeout(r.cfg.connectTimeout) {
		return fmt.Errorf("连接 %s 超时", r.cfg.broker)
	}
	if err := token.Error(); err != nil {
		return fmt.Errorf("连接 %s 失败: %w", r.cfg.broker, err)
	}
	fmt.Printf("connected: %s\n", r.cfg.broker)
	return nil
}

func (r *runner) subscribe() error {
	token := r.client.Subscribe(r.cfg.subTopic, byte(r.cfg.qos), func(_ mqtt.Client, msg mqtt.Message) {
		r.col.handle(msg.Payload(), r.start, r.cfg.verbose)
	})
	if !token.WaitTimeout(r.cfg.connectTimeout) {
		return fmt.Errorf("订阅 %s 超时", r.cfg.subTopic)
	}
	if err := token.Error(); err != nil {
		return fmt.Errorf("订阅 %s 失败: %w", r.cfg.subTopic, err)
	}
	fmt.Printf("subscribed: %s\n", r.cfg.subTopic)
	return nil
}

func (r *runner) runOverwrite() error {
	aID := r.newID("A")
	bID := r.newID("B")

	fmt.Printf("\n== overwrite ==\n")
	if err := r.publish(aID, r.cfg.valueA); err != nil {
		return err
	}
	if r.cfg.interval > 0 {
		time.Sleep(r.cfg.interval)
	}
	if err := r.publish(bID, r.cfg.valueB); err != nil {
		return err
	}

	time.Sleep(r.cfg.wait)
	r.report("overwrite", aID, bID)
	return nil
}

func (r *runner) runCross() error {
	aID := r.newID("A")
	bID := r.newID("B")

	fmt.Printf("\n== cross ==\n")
	if err := r.publishTo(r.cfg.device, r.cfg.property, aID, r.cfg.valueA); err != nil {
		return err
	}
	if r.cfg.interval > 0 {
		time.Sleep(r.cfg.interval)
	}
	if err := r.publishTo(r.cfg.deviceB, r.cfg.propertyB, bID, r.cfg.valueB); err != nil {
		return err
	}

	time.Sleep(r.cfg.wait)
	r.reportCross(aID, bID)
	return nil
}

func (r *runner) runSafe() error {
	aID := r.newID("A")
	bID := r.newID("B")

	fmt.Printf("\n== safe ==\n")
	if err := r.publish(aID, r.cfg.valueA); err != nil {
		return err
	}
	if !r.waitForAck(aID, r.cfg.ackWait) {
		fmt.Printf("A 在 %v 内没有回执，出于安全不发送 B\n", r.cfg.ackWait)
		r.report("safe-aborted", aID, bID)
		return nil
	}
	if err := r.publish(bID, r.cfg.valueB); err != nil {
		return err
	}

	time.Sleep(r.cfg.wait)
	r.report("safe", aID, bID)
	return nil
}

func (r *runner) publish(id, value string) error {
	return r.publishTo(r.cfg.device, r.cfg.property, id, value)
}

func (r *runner) publishTo(device, property, id, value string) error {
	payload, err := makePayload(device, id, property, value)
	if err != nil {
		return err
	}
	r.col.watch(id)
	fmt.Printf("%8dms publish id=%s device=%s property=%s value=%s payload=%s\n",
		time.Since(r.start).Milliseconds(), id, device, property, value, payload)

	token := r.client.Publish(r.cfg.pubTopic, byte(r.cfg.qos), false, payload)
	if !token.WaitTimeout(r.cfg.publishTimeout) {
		return fmt.Errorf("publish id=%s 超时", id)
	}
	if err := token.Error(); err != nil {
		return fmt.Errorf("publish id=%s 失败: %w", id, err)
	}
	return nil
}

func (r *runner) waitForAck(id string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if r.col.count(id) > 0 {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return r.col.count(id) > 0
}

func (r *runner) reportCross(aID, bID string) {
	aCount := r.col.count(aID)
	bCount := r.col.count(bID)

	fmt.Println("\n--- summary ---")
	fmt.Printf("A id=%s acks=%d\n", aID, aCount)
	fmt.Printf("B id=%s acks=%d\n", bID, bCount)
	r.col.printEvents(aID, bID)

	switch {
	case aCount == 1 && bCount == 1:
		fmt.Println("verdict: CROSS_BOTH_ACKED（两台设备各自一次回执）")
	case aCount > 1 || bCount > 1:
		fmt.Println("verdict: CROSS_DUPLICATE_ACK（某台设备收到多次回执）")
		r.exitCode = 4
	case aCount == 0 && bCount == 0:
		fmt.Println("verdict: CROSS_BOTH_LOST（两台设备都没有回执）")
		r.exitCode = 4
	default:
		fmt.Println("verdict: CROSS_ACK_MISMATCH（一台有一台没有）")
		r.exitCode = 4
	}
}

func (r *runner) report(mode, aID, bID string) {
	aCount := r.col.count(aID)
	bCount := r.col.count(bID)

	fmt.Println("\n--- summary ---")
	fmt.Printf("A id=%s acks=%d\n", aID, aCount)
	fmt.Printf("B id=%s acks=%d\n", bID, bCount)
	r.col.printEvents(aID, bID)

	switch mode {
	case "overwrite":
		switch {
		case aCount == 0 && bCount >= 2:
			fmt.Println("verdict: OVERWRITE_REPRODUCED（A 无回执，B 收到多次）")
		case aCount == 0 && bCount == 1:
			fmt.Println("verdict: FIRST_ACK_LOST（A 无回执，B 一次；首条可能被丢弃/合并）")
			r.exitCode = 2
		case aCount >= 1 && bCount == 1:
			fmt.Println("verdict: NO_OVERWRITE（A/B 各自一次）")
		default:
			fmt.Println("verdict: UNEXPECTED（请结合原始回执判断）")
			r.exitCode = 2
		}
	case "safe":
		if aCount == 1 && bCount == 1 {
			fmt.Println("verdict: SAFE_CONFIRMED（A/B 各自一次）")
		} else {
			fmt.Println("verdict: SAFE_NOT_CONFIRMED（期望 A=1 B=1）")
			r.exitCode = 3
		}
	case "safe-aborted":
		fmt.Println("verdict: SAFE_ABORTED（A 无回执，未发 B）")
		r.exitCode = 3
	}
}

func (r *runner) newID(suffix string) string {
	return fmt.Sprintf("gwtest-%d-%s", time.Now().UnixNano(), suffix)
}

func makePayload(device, id, property, value string) (string, error) {
	v, err := parseValue(value)
	if err != nil {
		return "", err
	}
	body := map[string]interface{}{
		"device": device,
		"id":     id,
		"data": map[string]interface{}{
			property: v,
		},
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("序列化 payload 失败: %w", err)
	}
	return string(b), nil
}

func parseValue(s string) (interface{}, error) {
	if i, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return i, nil
	}
	if b, err := strconv.ParseBool(strings.TrimSpace(s)); err == nil {
		return b, nil
	}
	return s, nil
}

type ackEvent struct {
	at     time.Duration
	id     string
	device string
	status int
	msg    string
	raw    string
}

type collector struct {
	mu      sync.Mutex
	watched map[string]bool
	events  []ackEvent
	byID    map[string][]ackEvent
}

func newCollector() *collector {
	return &collector{
		watched: make(map[string]bool),
		byID:    make(map[string][]ackEvent),
	}
}

func (c *collector) watch(id string) {
	c.mu.Lock()
	c.watched[id] = true
	c.mu.Unlock()
}

func (c *collector) count(id string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.byID[id])
}

func (c *collector) handle(payload []byte, start time.Time, verbose bool) {
	var p struct {
		Device    string `json:"device"`
		ID        string `json:"id"`
		RequestID string `json:"requestId"`
		Data      struct {
			Status int    `json:"status"`
			Msg    string `json:"msg"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		if verbose {
			fmt.Printf("%8dms ack raw=%s\n", time.Since(start).Milliseconds(), string(payload))
		}
		return
	}
	id := p.ID
	if id == "" {
		id = p.RequestID
	}

	c.mu.Lock()
	if !c.watched[id] {
		c.mu.Unlock()
		return
	}
	ev := ackEvent{
		at:     time.Since(start),
		id:     id,
		device: p.Device,
		status: p.Data.Status,
		msg:    p.Data.Msg,
		raw:    string(payload),
	}
	c.events = append(c.events, ev)
	c.byID[id] = append(c.byID[id], ev)
	c.mu.Unlock()

	if verbose {
		fmt.Printf("%8dms ack id=%s device=%s status=%d msg=%q\n",
			ev.at.Milliseconds(), ev.id, ev.device, ev.status, ev.msg)
	}
}

func (c *collector) printEvents(ids ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		for _, ev := range c.byID[id] {
			fmt.Printf("  %8dms id=%s status=%d msg=%q raw=%s\n",
				ev.at.Milliseconds(), ev.id, ev.status, ev.msg, ev.raw)
		}
	}
}
