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
  // 画面が決めた言語が届くまでは、Mac の言語に合わせる。
  var lang = Locale.preferredLanguages.lazy.compactMap { l in ["ja", "en", "zh"].first { l.hasPrefix($0) } }.first ?? "en"
  func say(_ ja: String, _ en: String, _ zh: String) -> String { lang == "ja" ? ja : lang == "zh" ? zh : en }

  func applicationDidFinishLaunching(_ n: Notification) {
    buildMenu()
    let conf = WKWebViewConfiguration()
    conf.userContentController.add(self, name: "drag")
    conf.userContentController.add(self, name: "lang")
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
    server.terminationHandler = { [weak self] p in
      DispatchQueue.main.async {
        guard let self, !self.quitting else { return }
        if p.terminationReason == .exit, p.terminationStatus == 75 { return self.reopen() }
        let a = NSAlert()
        a.messageText = self.say("LocalDesk を続行できません", "LocalDesk can’t continue", "LocalDesk 无法继续运行")
        a.informativeText = self.say("アプリを再起動してください。解決しない場合は、次のログを確認してください。", "Restart the app. If the problem continues, check this log: ", "请重新启动应用。如果仍未解决，请查看日志：") + "~/Library/Application Support/LocalDesk/localdesk.log"
        a.runModal()
        NSApp.terminate(nil)
      }
    }
    do { try server.run() } catch {
      NSAlert(error: error).runModal()
      NSApp.terminate(nil)
    }
  }

  // 本体がアプリを新しい版に入れ替えて終わったので、新しい方を開いてから終わる。
  func reopen() {
    quitting = true
    let c = NSWorkspace.OpenConfiguration()
    c.createsNewApplicationInstance = true
    c.environment = ProcessInfo.processInfo.environment.filter { $0.key.hasPrefix("LOCALDESK_") && $0.key != "LOCALDESK_PARENT" }
    NSWorkspace.shared.openApplication(at: Bundle.main.bundleURL, configuration: c) { _, e in
      DispatchQueue.main.async {
        if let e { NSAlert(error: e).runModal() }
        NSApp.terminate(nil)
      }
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
    if m.name == "lang" {
      if m.frameInfo.isMainFrame, let v = m.body as? String, v != lang {
        lang = v
        buildMenu()
      }
      return
    }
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
    add("LocalDesk", [(say("LocalDesk について", "About LocalDesk", "关于 LocalDesk"), #selector(NSApplication.orderFrontStandardAboutPanel(_:)), ""), ("-", nil, ""), (say("LocalDesk を隠す", "Hide LocalDesk", "隐藏 LocalDesk"), #selector(NSApplication.hide(_:)), "h"), (say("LocalDesk を終了", "Quit LocalDesk", "退出 LocalDesk"), #selector(NSApplication.terminate(_:)), "q")])
    add(say("編集", "Edit", "编辑"), [(say("取り消す", "Undo", "撤销"), Selector(("undo:")), "z"), ("-", nil, ""), (say("カット", "Cut", "剪切"), #selector(NSText.cut(_:)), "x"), (say("コピー", "Copy", "拷贝"), #selector(NSText.copy(_:)), "c"), (say("ペースト", "Paste", "粘贴"), #selector(NSText.paste(_:)), "v"), (say("すべてを選択", "Select All", "全选"), #selector(NSText.selectAll(_:)), "a")])
    add(say("ウインドウ", "Window", "窗口"), [(say("閉じる", "Close", "关闭"), #selector(NSWindow.performClose(_:)), "w"), (say("しまう", "Minimize", "最小化"), #selector(NSWindow.performMiniaturize(_:)), "m"), (say("読み込み直す", "Reload", "重新载入"), #selector(WKWebView.reload(_:)), "r")])
    NSApp.mainMenu = bar
  }
}

let app = NSApplication.shared
let delegate = App()
app.delegate = delegate
app.setActivationPolicy(.regular)
app.run()
