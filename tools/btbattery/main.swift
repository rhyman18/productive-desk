import CoreBluetooth
import Foundation

struct Reading: Encodable {
    let name: String
    let battery: Int
}

struct Report: Encodable {
    let updatedAt: String
    let devices: [Reading]
}

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data("desk-bt: \(message)\n".utf8))
    exit(1)
}

final class Reader: NSObject, CBCentralManagerDelegate, CBPeripheralDelegate {
    let batteryService = CBUUID(string: "180F")
    let batteryLevel = CBUUID(string: "2A19")
    let hidService = CBUUID(string: "1812")
    let output: URL
    var central: CBCentralManager!
    var started = false
    var pending: [CBPeripheral] = []
    var readings: [Reading] = []

    init(output: URL) {
        self.output = output
        super.init()
        central = CBCentralManager(delegate: self, queue: nil)
        perform(#selector(timeout), with: nil, afterDelay: 20)
    }

    func centralManagerDidUpdateState(_ c: CBCentralManager) {
        switch c.state {
        case .poweredOn:
            break
        case .unauthorized:
            fail("Bluetooth permission denied; allow Desk Bluetooth in System Settings > Privacy & Security > Bluetooth")
        case .poweredOff, .unsupported:
            fail("Bluetooth is off or unsupported")
        default:
            return
        }
        guard !started else { return }
        started = true
        pending = c.retrieveConnectedPeripherals(withServices: [batteryService, hidService])
        if pending.isEmpty { return save() }
        for p in pending {
            p.delegate = self
            c.connect(p)
        }
    }

    func centralManager(_ c: CBCentralManager, didConnect p: CBPeripheral) {
        p.discoverServices([batteryService])
    }

    func centralManager(_ c: CBCentralManager, didFailToConnect p: CBPeripheral, error: Error?) {
        finish(p, nil)
    }

    func peripheral(_ p: CBPeripheral, didDiscoverServices error: Error?) {
        guard let s = p.services?.first(where: { $0.uuid == batteryService }) else { return finish(p, nil) }
        p.discoverCharacteristics([batteryLevel], for: s)
    }

    func peripheral(_ p: CBPeripheral, didDiscoverCharacteristicsFor s: CBService, error: Error?) {
        guard let ch = s.characteristics?.first(where: { $0.uuid == batteryLevel }) else { return finish(p, nil) }
        p.readValue(for: ch)
    }

    func peripheral(_ p: CBPeripheral, didUpdateValueFor ch: CBCharacteristic, error: Error?) {
        finish(p, ch.value?.first.map { Int($0) })
    }

    func finish(_ p: CBPeripheral, _ level: Int?) {
        guard pending.contains(p) else { return }
        pending.removeAll { $0 == p }
        if let level, level <= 100, let name = p.name {
            readings.append(Reading(name: name, battery: level))
        }
        if pending.isEmpty { save() }
    }

    func save() {
        let report = Report(updatedAt: ISO8601DateFormatter().string(from: Date()), devices: readings)
        do {
            try JSONEncoder().encode(report).write(to: output, options: .atomic)
        } catch {
            fail("write \(output.path): \(error.localizedDescription)")
        }
        exit(0)
    }

    @objc func timeout() {
        guard started else { fail("Bluetooth not ready; waiting for permission?") }
        let names = pending.map { $0.name ?? "unknown" }.joined(separator: ", ")
        FileHandle.standardError.write(Data("desk-bt: timeout reading \(names)\n".utf8))
        save()
    }
}

guard CommandLine.arguments.count == 2 else { fail("usage: desk-bt <output.json>") }
let reader = Reader(output: URL(fileURLWithPath: CommandLine.arguments[1]))
RunLoop.main.run()
