// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "kodama_passkeys",
    platforms: [.iOS("15.0"), .macOS("12.0")],
    products: [.library(name: "kodama-passkeys", targets: ["kodama_passkeys"])],
    targets: [.target(name: "kodama_passkeys")]
)
