import Foundation
import NetworkExtension
import SystemExtensions

let providerID = "\(Bundle.main.bundleIdentifier!).provider"

func finish(_ message: String, status: Int32 = 0) -> Never {
    print(message)
    exit(status)
}

final class Installer: NSObject, OSSystemExtensionRequestDelegate {
    func requestNeedsUserApproval(_ request: OSSystemExtensionRequest) {
        print("请在系统设置中批准 Mihomo 透明代理探针。")
    }

    func request(_ request: OSSystemExtensionRequest,
                 actionForReplacingExtension existing: OSSystemExtensionProperties,
                 withExtension replacement: OSSystemExtensionProperties) -> OSSystemExtensionRequest.ReplacementAction {
        .replace
    }

    func request(_ request: OSSystemExtensionRequest, didFinishWithResult result: OSSystemExtensionRequest.Result) {
        if result == .willCompleteAfterReboot {
            finish("重启后完成。")
        }
        finish("系统扩展操作完成。")
    }

    func request(_ request: OSSystemExtensionRequest, didFailWithError error: Error) {
        finish("系统扩展操作失败：\(error)", status: 1)
    }
}

let installer = Installer()
let arguments = Array(CommandLine.arguments.dropFirst())
let command = arguments.first
let pids = arguments.dropFirst().compactMap { Int32($0) }.filter { $0 > 0 }

switch command {
case "install" where arguments.count == 1, "uninstall" where arguments.count == 1:
    let request = command == "install"
        ? OSSystemExtensionRequest.activationRequest(forExtensionWithIdentifier: providerID, queue: .main)
        : OSSystemExtensionRequest.deactivationRequest(forExtensionWithIdentifier: providerID, queue: .main)
    request.delegate = installer
    OSSystemExtensionManager.shared.submitRequest(request)
case "start" where !pids.isEmpty && pids.count == arguments.count - 1,
     "stop" where arguments.count == 1:
    NETransparentProxyManager.loadAllFromPreferences { managers, error in
        if let error { finish("读取代理配置失败：\(error)", status: 1) }
        let existing = managers?.first { ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerID }

        if command == "stop" {
            guard let existing else { finish("没有探针配置。") }
            existing.connection.stopVPNTunnel()
            existing.removeFromPreferences { error in
                if let error { finish("移除探针配置失败：\(error)", status: 1) }
                finish("探针配置已移除。")
            }
            return
        }

        let manager = existing ?? NETransparentProxyManager()
        let config = NETunnelProviderProtocol()
        config.providerBundleIdentifier = providerID
        config.serverAddress = "Mihomo PID Probe"
        manager.protocolConfiguration = config
        manager.localizedDescription = "Mihomo PID Probe"
        manager.isEnabled = true
        manager.saveToPreferences { error in
            if let error { finish("保存探针配置失败：\(error)", status: 1) }
            manager.loadFromPreferences { error in
                if let error { finish("重新读取探针配置失败：\(error)", status: 1) }
                do {
                    try manager.connection.startVPNTunnel(options: [
                        "pids": pids.map(String.init).joined(separator: ",") as NSString
                    ])
                    finish("已请求启动探针。等待系统日志中的 probe ready。")
                } catch {
                    finish("启动探针失败：\(error)", status: 1)
                }
            }
        }
    }
default:
    finish("用法：MihomoProxyProbe install | start PID [PID ...] | stop | uninstall", status: 2)
}

dispatchMain()
