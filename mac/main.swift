import Cocoa
import WebKit

// ドラッグを始めるにはマウスの操作そのものが必要なので、最後の 1 つを覚えておく。
final class Web: WKWebView {
  var last: NSEvent?
  override func mouseDown(with e: NSEvent) { last = e; super.mouseDown(with: e) }
  override func mouseDragged(with e: NSEvent) { last = e; super.mouseDragged(with: e) }
}

// サーバー本体は同梱の localdesk で、このアプリはそれを起動して画面を映す窓だけを受け持つ。
final class App: NSObject, NSApplicationDelegate, NSWindowDelegate, WKUIDelegate, WKNavigationDelegate, WKDownloadDelegate, WKScriptMessageHandler, NSDraggingSource {
  var window: NSWindow!
  var web: Web!
  let server = Process()
  var activity: NSObjectProtocol?
  var quitting = false
  var saved: [ObjectIdentifier: URL] = [:]

  func applicationDidFinishLaunching(_ n: Notification) {
    buildMenu()
    let conf = WKWebViewConfiguration()
    conf.userContentController.add(self, name: "drag")
    web = Web(frame: .zero, configuration: conf)
    web.uiDelegate = self
    web.navigationDelegate = self
    window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1180, height: 780), styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
    window.title = "LocalDesk"
    window.minSize = NSSize(width: 420, height: 480)
    window.contentView = web
    window.isReleasedWhenClosed = false
    window.delegate = self
    window.center()
    window.setFrameAutosaveName("main")
    window.makeKeyAndOrderFront(nil)
    NSApp.activate(ignoringOtherApps: true)
    // 窓を閉じている間も、ほかの端末からの通信に遅れず応じるため。
    activity = ProcessInfo.processInfo.beginActivity(options: .userInitiatedAllowingIdleSystemSleep, reason: "ほかの端末とつながっています")
    startServer()
  }

  func startServer() {
    server.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/localdesk")
    var env = ProcessInfo.processInfo.environment
    env["LOCALDESK_PARENT"] = "1"
    server.environment = env
    let out = Pipe()
    server.standardOutput = out
    var text = ""
    out.fileHandleForReading.readabilityHandler = { [weak self] h in
      text += String(decoding: h.availableData, as: UTF8.self)
      guard let line = text.split(separator: "\n").first(where: { $0.hasPrefix("URL ") }), text.contains("\n"), let u = URL(string: String(line.dropFirst(4))) else { return }
      h.readabilityHandler = nil
      DispatchQueue.main.async { self?.web.load(URLRequest(url: u)) }
    }
    server.terminationHandler = { [weak self] _ in
      DispatchQueue.main.async {
        guard let self, !self.quitting else { return }
        let a = NSAlert()
        a.messageText = "LocalDesk を続行できません"
        a.informativeText = "アプリを再起動してください。解決しない場合は、次のログを確認してください。~/Library/Application Support/LocalDesk/localdesk.log"
        a.runModal()
        NSApp.terminate(nil)
      }
    }
    do { try server.run() } catch {
      NSAlert(error: error).runModal()
      NSApp.terminate(nil)
    }
  }

  func applicationWillTerminate(_ n: Notification) {
    quitting = true
    window.orderOut(nil)
    if server.isRunning {
      server.terminate()
      server.waitUntilExit()
    }
  }

  func applicationShouldTerminateAfterLastWindowClosed(_ s: NSApplication) -> Bool { false }
  func applicationShouldHandleReopen(_ s: NSApplication, hasVisibleWindows v: Bool) -> Bool {
    window.makeKeyAndOrderFront(nil)
    return true
  }

  func webView(_ w: WKWebView, runOpenPanelWith p: WKOpenPanelParameters, initiatedByFrame f: WKFrameInfo, completionHandler done: @escaping ([URL]?) -> Void) {
    let o = NSOpenPanel()
    o.allowsMultipleSelection = p.allowsMultipleSelection
    o.beginSheetModal(for: window) { done($0 == .OK ? o.urls : nil) }
  }

  // LocalDesk の画面だけを映し、ほかのページは普段のブラウザーで開く。
  func webView(_ w: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler done: @escaping (WKNavigationActionPolicy) -> Void) {
    if a.shouldPerformDownload { return done(.download) }
    guard let u = a.request.url, u.host == "127.0.0.1" || u.scheme == "about" || u.scheme == "blob" else {
      if let u = a.request.url, u.scheme == "https" || u.scheme == "http" { NSWorkspace.shared.open(u) }
      return done(.cancel)
    }
    done(.allow)
  }
  func webView(_ w: WKWebView, decidePolicyFor r: WKNavigationResponse, decisionHandler done: @escaping (WKNavigationResponsePolicy) -> Void) {
    let d = (r.response as? HTTPURLResponse)?.value(forHTTPHeaderField: "Content-Disposition") ?? ""
    done(d.hasPrefix("attachment") || !r.canShowMIMEType ? .download : .allow)
  }
  func webView(_ w: WKWebView, navigationAction: WKNavigationAction, didBecome d: WKDownload) { d.delegate = self }
  func webView(_ w: WKWebView, navigationResponse: WKNavigationResponse, didBecome d: WKDownload) { d.delegate = self }
  func webViewWebContentProcessDidTerminate(_ w: WKWebView) { w.reload() }

  func download(_ d: WKDownload, decideDestinationUsing r: URLResponse, suggestedFilename name: String, completionHandler done: @escaping (URL?) -> Void) {
    let p = NSSavePanel()
    p.nameFieldStringValue = name
    p.directoryURL = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first
    p.beginSheetModal(for: window) { [weak self] res in
      guard res == .OK, let u = p.url else { return done(nil) }
      // 上書きするかは保存の画面で確かめ終わっている。WKDownload は既存のファイルには書けない。
      try? FileManager.default.removeItem(at: u)
      self?.saved[ObjectIdentifier(d)] = u
      done(u)
    }
  }
  func downloadDidFinish(_ d: WKDownload) {
    if let u = saved.removeValue(forKey: ObjectIdentifier(d)) { NSWorkspace.shared.activateFileViewerSelecting([u]) }
  }
  func download(_ d: WKDownload, didFailWithError e: Error, resumeData: Data?) {
    saved.removeValue(forKey: ObjectIdentifier(d))
    if (e as NSError).code != NSURLErrorCancelled { NSAlert(error: e).runModal() }
  }

  // 画面で始まったドラッグを、本物のファイルのドラッグに引き継ぐ。Finder やほかのアプリにそのまま渡せる。
  func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) {
    guard m.frameInfo.isMainFrame, m.frameInfo.request.url?.host == "127.0.0.1", let paths = m.body as? [String], !paths.isEmpty,
      NSEvent.pressedMouseButtons & 1 == 1, let e = web.last else { return dragDone() }
    let at = web.convert(e.locationInWindow, from: nil)
    let items = paths.enumerated().map { i, p -> NSDraggingItem in
      let d = NSDraggingItem(pasteboardWriter: URL(fileURLWithPath: p) as NSURL)
      let gap = CGFloat(min(i, 4) * 4)
      d.setDraggingFrame(NSRect(x: at.x - 24 + gap, y: at.y - 24 + gap, width: 48, height: 48), contents: NSWorkspace.shared.icon(forFile: p))
      return d
    }
    let s = web.beginDraggingSession(with: items, event: e, source: self)
    s.draggingFormation = .pile
  }
  func dragDone() { web.evaluateJavaScript("dispatchEvent(new Event('dragdone'))") }
  // 外へは複製だけを渡す。移動を許すと、共有フォルダからファイルが消えてしまう。
  func draggingSession(_ s: NSDraggingSession, sourceOperationMaskFor c: NSDraggingContext) -> NSDragOperation { c == .withinApplication ? [.copy, .move, .generic] : .copy }
  func draggingSession(_ s: NSDraggingSession, endedAt p: NSPoint, operation o: NSDragOperation) { dragDone() }

  func buildMenu() {
    let bar = NSMenu()
    func add(_ title: String, _ items: [(String, Selector?, String)]) {
      let m = NSMenu(title: title)
      for (t, s, k) in items { m.addItem(t == "-" ? .separator() : NSMenuItem(title: t, action: s, keyEquivalent: k)) }
      let i = NSMenuItem()
      i.submenu = m
      bar.addItem(i)
    }
    add("LocalDesk", [("LocalDesk について", #selector(NSApplication.orderFrontStandardAboutPanel(_:)), ""), ("-", nil, ""), ("LocalDesk を隠す", #selector(NSApplication.hide(_:)), "h"), ("LocalDesk を終了", #selector(NSApplication.terminate(_:)), "q")])
    add("編集", [("取り消す", Selector(("undo:")), "z"), ("-", nil, ""), ("カット", #selector(NSText.cut(_:)), "x"), ("コピー", #selector(NSText.copy(_:)), "c"), ("ペースト", #selector(NSText.paste(_:)), "v"), ("すべてを選択", #selector(NSText.selectAll(_:)), "a")])
    add("ウインドウ", [("閉じる", #selector(NSWindow.performClose(_:)), "w"), ("しまう", #selector(NSWindow.performMiniaturize(_:)), "m"), ("読み込み直す", #selector(WKWebView.reload(_:)), "r")])
    NSApp.mainMenu = bar
  }
}

let app = NSApplication.shared
let delegate = App()
app.delegate = delegate
app.setActivationPolicy(.regular)
app.run()
