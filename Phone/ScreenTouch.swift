import Combine
import Foundation

/// Native touch handling stays on the video surface. Only the right button's state goes to React Native.
@MainActor
final class ScreenTouch {
    private enum Motion { case idle, press, move, drag, two, scroll }
    private let send: (Gesture) -> Void
    private let slop: CGFloat = 8
    private let doubleTime: TimeInterval = 0.26
    private var motion = Motion.idle
    private var origin = CGPoint.zero
    private var began: TimeInterval = 0
    private var lastUpdate: TimeInterval = 0
    private var span: CGFloat = 0
    private var lastY: CGFloat = 0
    private var pending: CGPoint?
    private var lastTap: TimeInterval = 0
    private var confirmation: Task<Void, Never>?
    @Published private(set) var rightClick = false
    var size = CGSize.zero {
        didSet { if oldValue != size { reset() } }
    }

    init(send: @escaping (Gesture) -> Void) { self.send = send }

    func arm(_ on: Bool) {
        guard on != rightClick else { return }
        cancel()
        rightClick = on
    }

    private func cancel() {
        confirmation?.cancel()
        pending = nil
        motion = .idle
    }

    func reset() {
        cancel()
        if rightClick { rightClick = false }
    }

    private func point(_ p: CGPoint) -> CGPoint {
        CGPoint(x:min(1,max(0,p.x / size.width)), y:min(1,max(0,p.y / size.height)))
    }

    private func single() {
        guard let pending else { return }
        self.pending = nil
        let p = point(pending)
        send(.click(p.x,p.y))
    }

    func begin(_ p: CGPoint, at time: TimeInterval) {
        guard size.width > 0, size.height > 0 else { return }
        confirmation?.cancel()
        if let pending, time - lastTap > doubleTime || hypot(p.x-pending.x,p.y-pending.y) > 2*slop {
            single()
        }
        origin = p
        began = time
        lastUpdate = 0
        motion = .press
    }

    func one(_ p: CGPoint, at time: TimeInterval, ended: Bool) {
        guard motion != .idle else { return }
        let held = time - began >= 0.4
        if motion == .press, hypot(p.x-origin.x,p.y-origin.y) > slop {
            if rightClick { reset(); return }
            single()
            motion = held ? .drag : .move
        }
        let to = point(p)
        if motion == .move, ended || time - lastUpdate >= 0.016 {
            send(.pointerMove(to.x,to.y))
            lastUpdate = time
        }
        guard ended else { return }
        let from = point(origin)
        if motion == .drag {
            send(.padDrag(from.x,from.y,to.x,to.y))
        } else if motion == .press {
            if rightClick {
                reset()
                send(.secondaryClick(from.x,from.y))
            } else if held {
                single()
                send(.click(from.x,from.y))
            } else if let pending {
                self.pending = nil
                let first = point(pending)
                send(.padDouble(first.x,first.y))
            } else {
                pending = origin
                lastTap = time
                confirmation = Task { [weak self, doubleTime] in
                    try? await Task.sleep(for:.seconds(doubleTime))
                    guard !Task.isCancelled else { return }
                    self?.single()
                }
            }
        }
        motion = .idle
    }

    func two(_ a: CGPoint, _ b: CGPoint, at time: TimeInterval, started: Bool, ended: Bool) {
        guard size.width > 0, size.height > 0 else { return }
        let mid = CGPoint(x:(a.x+b.x)/2, y:(a.y+b.y)/2)
        let distance = hypot(a.x-b.x,a.y-b.y)
        if started {
            reset()
            origin = mid
            span = distance
            lastY = point(mid).y
            lastUpdate = 0
            motion = .two
            return
        }
        if motion == .two {
            // Don't translate a pinch or horizontal gesture into a wheel event.
            if abs(distance-span) > slop { reset(); return }
            let dy = abs(mid.y-origin.y)
            if dy > slop && dy > abs(mid.x-origin.x) { motion = .scroll }
        }
        if motion == .scroll, ended || time - lastUpdate >= 0.032 {
            let from = point(origin), y = point(mid).y
            let delta = Int(((y-lastY)*10_000).rounded())
            if delta != 0 { send(.scrollPixels(from.x,from.y,delta)) }
            lastY = y
            lastUpdate = time
        }
        if ended { cancel() }
    }
}

#if os(iOS)
import SwiftUI
import UIKit

struct TouchSurface: UIViewRepresentable {
    let input: ScreenTouch

    func makeUIView(context: Context) -> Field {
        let field = Field()
        field.isMultipleTouchEnabled = true
        field.input = input
        return field
    }

    func updateUIView(_ field: Field, context: Context) {
        if field.input !== input {
            field.input?.reset()
            field.input = input
            input.size = field.bounds.size
        }
    }

    static func dismantleUIView(_ field: Field, coordinator: ()) {
        field.input?.reset()
    }

    final class Field: UIView {
        weak var input: ScreenTouch?

        override func layoutSubviews() {
            super.layoutSubviews()
            input?.size = bounds.size
        }

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            receive(event, started:true)
        }
        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
            receive(event)
        }
        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
            receive(event, ended:true)
        }
        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
            input?.reset()
        }

        private func receive(_ event: UIEvent?, started: Bool = false, ended: Bool = false) {
            guard let event, let touches = event.touches(for:self), let first = touches.first else { return }
            let p = first.location(in:self)
            if touches.count == 2, let second = touches.first(where: { $0 !== first }) {
                input?.two(p,second.location(in:self),at:event.timestamp,started:started,ended:ended)
            } else if touches.count > 2 {
                input?.reset()
            } else if started {
                input?.begin(p,at:event.timestamp)
            } else {
                input?.one(p,at:event.timestamp,ended:ended)
            }
        }
    }
}
#endif
