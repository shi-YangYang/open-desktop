import React
import React_RCTAppDelegate
import ReactAppDependencyProvider
import SwiftUI

/// One local React surface stays mounted as the native picture expands above it.
struct MobileSurface: UIViewRepresentable {
    let client: PhoneClient

    final class Coordinator: RCTDefaultReactNativeFactoryDelegate {
        lazy var factory = RCTReactNativeFactory(delegate: self)

        override func bundleURL() -> URL? {
            Bundle.main.url(forResource: "main", withExtension: "jsbundle")
        }
    }

    func makeCoordinator() -> Coordinator {
        let delegate = Coordinator()
        delegate.dependencyProvider = RCTAppDependencyProvider()
        return delegate
    }

    func makeUIView(context: Context) -> UIView {
        let view = context.coordinator.factory.rootViewFactory.view(withModuleName: "OpenDesktop")
        client.surface = view
        view.backgroundColor = .clear
        return view
    }

    func updateUIView(_ uiView: UIView, context: Context) {}
}
