package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

type Tab struct {
	Description          string `json:"description"`
	DevtoolsFrontendUrl  string `json:"devtoolsFrontendUrl"`
	ID                   string `json:"id"`
	Title                string `json:"title"`
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerUrl string `json:"webSocketDebuggerUrl"`
}

type Command struct {
	ID     int         `json:"id"`
	Method string      `json:"method"`
	Params interface{} `json:"params,omitempty"`
}

type Response struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type Browser struct {
	conn   *websocket.Conn
	nextID int
}

type MarketData struct {
	Timestamp     int64
	PriceToBeat   string
	CurrentPrice  string
	BuyUpPrice    string
	BuyDownPrice  string
	TimeRemaining string
	Volume        string
	Buttons       []string
	PricesOnPage  string
	RawText       string
}

func main() {
	clearScreen()
	printHeader()

	timestamp := (time.Now().Unix() / 300) * 300
	url := fmt.Sprintf("https://polymarket.com/event/btc-updown-5m-%d", timestamp)

	fmt.Printf("\n🚀 Launching Chrome (side by side mode)...\n")

	cmd := exec.Command("chrome.exe",
		"--remote-debugging-port=9222",
		"--user-data-dir=C:\\chrome-debug",
		"--window-position=960,0",
		"--window-size=960,1080",
		url,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0,
	}

	if err := cmd.Start(); err != nil {
		log.Fatal("Failed to launch Chrome:", err)
	}

	time.Sleep(1 * time.Second)

	moveCurrentWindow()

	fmt.Printf("⏳ Waiting for Chrome to initialize")
	for i := 0; i < 5; i++ {
		time.Sleep(1 * time.Second)
		fmt.Printf(".")
	}
	fmt.Println(" Done!")

	var tabs []Tab
	for i := 0; i < 10; i++ {
		tabs = getTabs()
		if len(tabs) > 0 {
			break
		}
		time.Sleep(1 * time.Second)
	}

	if len(tabs) == 0 {
		log.Fatal("❌ No tabs found")
	}

	var polymarketTab *Tab
	for i := range tabs {
		if strings.Contains(tabs[i].URL, "polymarket") {
			polymarketTab = &tabs[i]
			break
		}
	}

	if polymarketTab == nil {
		polymarketTab = &tabs[0]
	}

	fmt.Printf("\n🔌 Connected to: %s\n", truncate(polymarketTab.Title, 40))

	conn, _, err := websocket.DefaultDialer.Dial(polymarketTab.WebSocketDebuggerUrl, nil)
	if err != nil {
		log.Fatal("Failed to connect:", err)
	}
	defer conn.Close()

	browser := &Browser{conn: conn, nextID: 1}
	browser.Enable()
	browser.EnableDOM()

	fmt.Printf("⏳ Waiting for page to load")
	for i := 0; i < 6; i++ {
		time.Sleep(1 * time.Second)
		fmt.Printf(".")
	}
	fmt.Println(" Ready!")

	dataChannel := make(chan MarketData)
	go monitorMarketData(browser, dataChannel)

	displayLoop(dataChannel)
}

func moveCurrentWindow() {
	exec.Command("powershell", "-Command",
		`$hwnd = (Get-Process -Id $PID).MainWindowHandle;`,
		`Move-Window -Handle $hwnd -X 0 -Y 0 -Width 960 -Height 1080`,
	).Run()
}

func monitorMarketData(browser *Browser, ch chan MarketData) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			data := extractMarketData(browser)
			ch <- data
		}
	}
}

func extractMarketData(browser *Browser) MarketData {
	data := MarketData{
		Timestamp: time.Now().Unix(),
	}

	text := browser.EvaluateScript("document.body.innerText")
	data.RawText = truncate(text, 500)

	data.PriceToBeat = extractPriceToBeat(text)

	data.CurrentPrice = browser.EvaluateScript(`
		(() => {
			const selectors = [
				'[class*="current-price"]',
				'[class*="btc-price"]',
				'[data-testid*="price"]'
			];
			for (let sel of selectors) {
				const el = document.querySelector(sel);
				if (el && el.textContent.match(/\$?\d/)) {
					return el.textContent.trim();
				}
			}
			return '';
		})()
	`)

	upDownPrices := browser.EvaluateScript(`
		(() => {
			const result = { up: '', down: '' };
			const allText = document.body.innerText;
			
			const upMatch = allText.match(/Buy\s*Up[^\d]*(\d+\.?\d*)/i);
			if (upMatch) result.up = upMatch[1];
			
			const downMatch = allText.match(/Buy\s*Down[^\d]*(\d+\.?\d*)/i);
			if (downMatch) result.down = downMatch[1];
			
			const yesMatch = allText.match(/Yes[^\d]*(\d+\.?\d*)/i);
			if (yesMatch && !result.up) result.up = yesMatch[1];
			
			const noMatch = allText.match(/No[^\d]*(\d+\.?\d*)/i);
			if (noMatch && !result.down) result.down = noMatch[1];
			
			return JSON.stringify(result);
		})()
	`)
	var prices struct {
		Up   string `json:"up"`
		Down string `json:"down"`
	}
	json.Unmarshal([]byte(upDownPrices), &prices)
	data.BuyUpPrice = prices.Up
	data.BuyDownPrice = prices.Down

	data.TimeRemaining = browser.EvaluateScript(`
		(() => {
			const els = document.querySelectorAll('[class*="timer"], [class*="countdown"], [class*="time"], [class*="remaining"]');
			for (let el of els) {
				const t = el.textContent.trim();
				if (t.match(/\d+:\d+/) || t.match(/\d+\s*(sec|min)/i)) {
					return t;
				}
			}
			return '';
		})()
	`)

	data.Volume = browser.EvaluateScript(`
		(() => {
			const els = document.querySelectorAll('*');
			for (let el of els) {
				const t = el.textContent;
				if (t.match(/volume/i) && t.match(/\$[\d,]+/i)) {
					return t.trim();
				}
			}
			return '';
		})()
	`)

	buttons := browser.GetButtonElements()
	for _, btn := range buttons {
		if btn["text"] != "" && len(btn["text"]) < 50 {
			data.Buttons = append(data.Buttons, btn["text"])
		}
	}
	if len(data.Buttons) > 10 {
		data.Buttons = data.Buttons[:10]
	}

	data.PricesOnPage = browser.EvaluateScript(`
		(() => {
			const prices = new Set();
			document.querySelectorAll('*').forEach(el => {
				if (el.children.length === 0) {
					const t = el.textContent.trim();
					if (t.match(/^\$?[\d,]+\.?\d*%?$/) && t.length < 15) {
						prices.add(t);
					}
				}
			});
			return Array.from(prices).slice(0, 10).join(' | ');
		})()
	`)

	return data
}

func displayLoop(ch chan MarketData) {
	var lastData MarketData

	for {
		select {
		case data := <-ch:
			lastData = data
			renderDisplay(lastData)
		default:
			time.Sleep(100 * time.Millisecond)
			renderDisplay(lastData)
		}
	}
}

func renderDisplay(data MarketData) {
	clearScreen()

	fmt.Println("╔══════════════════════════════════════════════════════════════╗")
	fmt.Println("║          POLYMARKET BTC 5-MINUTE MARKET MONITOR              ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════╣")
	fmt.Printf("║  📅 Time: %-50s ║\n", time.Unix(data.Timestamp, 0).Format("2006-01-02 15:04:05"))
	fmt.Println("╠══════════════════════════════════════════════════════════════╣")

	fmt.Println("║                    📊 MARKET DATA                            ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════╣")

	if data.PriceToBeat != "" {
		fmt.Printf("║  🎯 Price to Beat:      %-37s ║\n", data.PriceToBeat)
	} else {
		fmt.Printf("║  🎯 Price to Beat:      %-37s ║\n", "Searching...")
	}

	if data.CurrentPrice != "" && data.CurrentPrice != "null" {
		fmt.Printf("║  💰 Current BTC Price:  %-37s ║\n", data.CurrentPrice)
	}

	fmt.Println("╠══════════════════════════════════════════════════════════════╣")
	fmt.Println("║                    💵 TRADING PRICES                         ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════╣")

	if data.BuyUpPrice != "" {
		fmt.Printf("║  📈 Buy Up (Yes):       %-37s ║\n", data.BuyUpPrice)
	} else {
		fmt.Printf("║  📈 Buy Up (Yes):       %-37s ║\n", "—")
	}

	if data.BuyDownPrice != "" {
		fmt.Printf("║  📉 Buy Down (No):      %-37s ║\n", data.BuyDownPrice)
	} else {
		fmt.Printf("║  📉 Buy Down (No):      %-37s ║\n", "—")
	}

	fmt.Println("╠══════════════════════════════════════════════════════════════╣")

	if data.TimeRemaining != "" && data.TimeRemaining != "null" {
		fmt.Printf("║  ⏱️  Time Remaining:     %-37s ║\n", data.TimeRemaining)
	}

	if data.Volume != "" && data.Volume != "null" {
		fmt.Printf("║  📊 Volume:             %-37s ║\n", truncate(data.Volume, 37))
	}

	fmt.Println("╠══════════════════════════════════════════════════════════════╣")
	fmt.Println("║                    🔘 AVAILABLE BUTTONS                      ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════╣")

	for i, btn := range data.Buttons {
		if i < 8 {
			fmt.Printf("║  %d. %-53s ║\n", i+1, truncate(btn, 53))
		}
	}
	if len(data.Buttons) == 0 {
		fmt.Printf("║  %-56s ║\n", "No buttons detected")
	}

	fmt.Println("╠══════════════════════════════════════════════════════════════╣")
	fmt.Println("║                    💲 PRICES DETECTED                        ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════╣")
	if data.PricesOnPage != "" && data.PricesOnPage != "null" {
		fmt.Printf("║  %-56s ║\n", truncate(data.PricesOnPage, 56))
	}

	fmt.Println("╠══════════════════════════════════════════════════════════════╣")
	fmt.Println("║                    📝 RAW TEXT PREVIEW                       ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════╣")

	lines := strings.Split(data.RawText, "\n")
	for i, line := range lines {
		if i < 5 && line != "" {
			fmt.Printf("║  %-56s ║\n", truncate(line, 56))
		}
	}

	fmt.Println("╚══════════════════════════════════════════════════════════════╝")
	fmt.Println("\n  💡 Browser displayed on the RIGHT side of screen")
	fmt.Println("  🔄 Data refreshes every 2 seconds | Press Ctrl+C to exit")
}

func clearScreen() {
	cmd := exec.Command("cmd", "/c", "cls")
	cmd.Stdout = os.Stdout
	cmd.Run()
}

func printHeader() {
	fmt.Println()
	fmt.Println("  ╔═══════════════════════════════════════════════════════════╗")
	fmt.Println("  ║     POLYMARKET BTC 5-MINUTE MARKET DATA EXTRACTOR        ║")
	fmt.Println("  ╚═══════════════════════════════════════════════════════════╝")
	fmt.Println()
}

func extractPriceToBeat(text string) string {
	patterns := []string{
		`Price to beat[:\s]+\$?([\d,]+\.?\d*)`,
		`beat[:\s]+\$?([\d,]+\.?\d*)`,
		`BTC[^\d]*([8-9]\d{2,3}[,.]?\d*)`,
	}

	for _, pattern := range patterns {
		re := regexp.MustCompile(pattern)
		matches := re.FindStringSubmatch(text)
		if len(matches) > 1 {
			return strings.ReplaceAll(matches[1], ",", "")
		}
	}
	return ""
}

func truncate(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

func parsePrice(s string) float64 {
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, "$", "")
	s = strings.TrimSpace(s)
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func (b *Browser) sendCommand(method string, params interface{}) json.RawMessage {
	cmd := Command{
		ID:     b.nextID,
		Method: method,
		Params: params,
	}
	b.nextID++

	if err := b.conn.WriteJSON(cmd); err != nil {
		return nil
	}

	for {
		var resp Response
		if err := b.conn.ReadJSON(&resp); err != nil {
			return nil
		}
		if resp.ID == cmd.ID {
			if resp.Error != nil {
				return nil
			}
			return resp.Result
		}
	}
}

func (b *Browser) Enable() {
	b.sendCommand("Page.enable", nil)
	b.sendCommand("Runtime.enable", nil)
}

func (b *Browser) EnableDOM() {
	b.sendCommand("DOM.enable", nil)
}

func (b *Browser) EvaluateScript(script string) string {
	result := b.sendCommand("Runtime.evaluate", map[string]interface{}{
		"expression": script,
	})

	var evalResult struct {
		Result struct {
			Value interface{} `json:"value"`
		} `json:"result"`
	}
	json.Unmarshal(result, &evalResult)

	switch v := evalResult.Result.Value.(type) {
	case string:
		return v
	default:
		if bytes, err := json.Marshal(v); err == nil {
			return string(bytes)
		}
		return fmt.Sprintf("%v", v)
	}
}

func (b *Browser) GetButtonElements() []map[string]string {
	script := `
		Array.from(document.querySelectorAll('button, input[type="button"], input[type="submit"], [role="button"]')).map(el => ({
			tag: el.tagName.toLowerCase(),
			text: (el.innerText || el.value || '').trim(),
			id: el.id || '',
			class: el.className || '',
			disabled: el.disabled
		}))
	`
	result := b.EvaluateScript(script)

	var buttons []map[string]string
	json.Unmarshal([]byte(result), &buttons)
	return buttons
}

func getTabs() []Tab {
	resp, err := http.Get("http://localhost:9222/json")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	var tabs []Tab
	json.Unmarshal(body, &tabs)
	return tabs
}
