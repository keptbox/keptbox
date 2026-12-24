import UIKit
import UniformTypeIdentifiers

/// "KeptBox" in the share menu of other apps. It only hands the files over (SharedIn) and opens KeptBox, which asks where they
/// go and uploads them: iOS ends this part soon after it closes, and gives it little memory.
class ShareViewController: UIViewController {
  private let turning = UIActivityIndicatorView(style: .large)
  private let text = UILabel()
  private var coming: SharedIn.Coming?
  private var loading: [Progress] = []
  private var left = false

  override func viewDidLoad() {
    super.viewDidLoad()
    view.backgroundColor = .systemBackground
    let bar = UINavigationBar()
    let item = UINavigationItem(title: "KeptBox")
    item.leftBarButtonItem = UIBarButtonItem(barButtonSystemItem: .cancel, target: self, action: #selector(cancel))
    bar.items = [item]
    text.textAlignment = .center
    text.numberOfLines = 0
    text.font = .preferredFont(forTextStyle: .body)
    text.adjustsFontForContentSizeCategory = true
    turning.startAnimating()
    let middle = UIStackView(arrangedSubviews: [turning, text])
    middle.axis = .vertical
    middle.spacing = 16
    for v in [bar, middle] {
      v.translatesAutoresizingMaskIntoConstraints = false
      view.addSubview(v)
    }
    let safe = view.safeAreaLayoutGuide
    NSLayoutConstraint.activate([
      bar.topAnchor.constraint(equalTo: safe.topAnchor), bar.leadingAnchor.constraint(equalTo: view.leadingAnchor), bar.trailingAnchor.constraint(equalTo: view.trailingAnchor),
      middle.centerYAnchor.constraint(equalTo: safe.centerYAnchor), middle.leadingAnchor.constraint(equalTo: safe.leadingAnchor, constant: 24), middle.trailingAnchor.constraint(equalTo: safe.trailingAnchor, constant: -24),
    ])
    take()
  }

  private func take() {
    let given = (extensionContext?.inputItems as? [NSExtensionItem] ?? []).flatMap { $0.attachments ?? [] }
    guard let coming = try? SharedIn.common?.coming() else { return stop() }
    self.coming = coming
    let all = DispatchGroup()
    for (i, one) in given.enumerated() {
      guard let type = one.registeredTypeIdentifiers.first(where: Self.isFile) else {
        coming.couldNotRead()
        continue
      }
      all.enter()
      loading.append(one.loadFileRepresentation(forTypeIdentifier: type) { file, _ in
        // The file is gone when this returns.
        do {
          guard let file else { throw CocoaError(.fileReadUnknown) }
          try coming.add(file, at: i)
        } catch { coming.couldNotRead() }
        all.leave()
      })
    }
    all.notify(queue: .main) { [weak self] in self?.handOver() }
  }

  /// A picture, a film, a document, or one of a kind iOS does not know, which it gives a made-up type (a name without an
  /// ending, 2026-12-24). Not a bare link.
  private static func isFile(_ id: String) -> Bool {
    guard let type = UTType(id) else { return false }
    return (type.conforms(to: .data) || type.isDynamic) && !type.conforms(to: .url)
  }

  private func handOver() {
    guard !left, let coming else { return }
    do { try coming.ready() } catch {
      coming.drop()
      return stop()
    }
    self.coming = nil
    // The way iOS leaves to a share part: the app is found among those who are asked after it.
    var next: UIResponder? = self
    while let now = next {
      if let app = now as? UIApplication, let url = URL(string: "keptbox://shared") {
        return app.open(url, options: [:]) { [weak self] ok in ok ? self?.close() : self?.stop() }
      }
      next = now.next
    }
    stop()
  }

  /// KeptBox did not open by itself. What was handed over waits, and is offered when it is opened.
  private func stop() {
    turning.stopAnimating()
    text.text = NSLocalizedString("Open KeptBox to go on.", comment: "")
  }

  private func close() { extensionContext?.completeRequest(returningItems: nil) }

  @objc private func cancel() {
    left = true
    loading.forEach { $0.cancel() }
    coming?.drop()
    extensionContext?.cancelRequest(withError: CocoaError(.userCancelled))
  }
}
