// audiocap captures the system audio mix with ScreenCaptureKit and writes
// raw PCM to stdout: 16 kHz, mono, signed 16-bit little-endian.
//
// The helper is intentionally a separate process: ScreenCaptureKit's async
// APIs and ObjC blocks are awkward to drive through cgo, and a crash here must
// not take the app down. All diagnostics go to stderr as JSON lines; stdout is
// reserved for audio bytes (or a single JSON document for --list/--probe).
//
// Requires the Screen Recording permission. Exit codes:
//
//	0  normal shutdown
//	2  Screen Recording permission missing
//	3  no display available
//	4  capture failed
//	5  bad usage
import CoreGraphics
import CoreMedia
import Darwin
import Foundation
import ScreenCaptureKit

let helperVersion = "0.1.0"
let exitPermissionMissing: Int32 = 2
let exitNoDisplay: Int32 = 3
let exitCaptureFailed: Int32 = 4
let exitUsage: Int32 = 5

/// Writes one JSON object as a line to stderr.
func emit(_ payload: [String: Any]) {
    guard JSONSerialization.isValidJSONObject(payload),
          let data = try? JSONSerialization.data(withJSONObject: payload) else { return }
    FileHandle.standardError.write(data)
    FileHandle.standardError.write(Data([0x0A]))
}

func fail(_ code: String, _ message: String, status: Int32 = exitCaptureFailed) -> Never {
    emit(["type": "error", "code": code, "message": message])
    exit(status)
}

func jsonLine(_ payload: [String: Any]) {
    guard let data = try? JSONSerialization.data(withJSONObject: payload) else { return }
    FileHandle.standardOutput.write(data)
    FileHandle.standardOutput.write(Data([0x0A]))
}

struct Options {
    var list = false
    var probe = false
    var requestPermission = false
    var displayID: UInt32 = 0
    var sampleRate = 16_000
    var channelCount = 1
    var seconds = 0.0
}

func parseOptions(_ arguments: [String]) -> Options {
    var options = Options()
    var index = 0
    func value(_ flag: String) -> String {
        index += 1
        guard index < arguments.count else {
            emit(["type": "error", "code": "bad_usage", "message": "missing value for \(flag)"])
            exit(exitUsage)
        }
        return arguments[index]
    }
    while index < arguments.count {
        switch arguments[index] {
        case "--list":
            options.list = true
        case "--probe":
            options.probe = true
        case "--request-permission":
            options.requestPermission = true
        case "--display":
            guard let id = UInt32(value("--display")) else {
                emit(["type": "error", "code": "bad_usage", "message": "invalid --display"])
                exit(exitUsage)
            }
            options.displayID = id
        case "--sample-rate":
            guard let rate = Int(value("--sample-rate")), rate >= 8_000, rate <= 96_000 else {
                emit(["type": "error", "code": "bad_usage", "message": "invalid --sample-rate"])
                exit(exitUsage)
            }
            options.sampleRate = rate
        case "--channel-count":
            guard let channels = Int(value("--channel-count")), channels == 1 else {
                emit(["type": "error", "code": "bad_usage", "message": "only mono capture is supported"])
                exit(exitUsage)
            }
            options.channelCount = channels
        case "--seconds":
            guard let seconds = Double(value("--seconds")), seconds >= 0 else {
                emit(["type": "error", "code": "bad_usage", "message": "invalid --seconds"])
                exit(exitUsage)
            }
            options.seconds = seconds
        case "--help", "-h":
            emit(["type": "help", "usage": "audiocap [--list] [--probe] [--request-permission] [--display ID] [--sample-rate HZ] [--seconds N]", "version": helperVersion])
            exit(0)
        default:
            emit(["type": "error", "code": "bad_usage", "message": "unknown argument \(arguments[index])"])
            exit(exitUsage)
        }
        index += 1
    }
    return options
}

/// Converts ScreenCaptureKit's audio buffers to interleaved s16le mono.
final class PCMWriter: NSObject, SCStreamOutput {
    private let output = FileHandle.standardOutput
    private(set) var sampleRate = 0
    private(set) var channels = 0
    private(set) var bytesWritten = 0
    private var announcedFormat = false

    func stream(_ stream: SCStream, didOutputSampleBuffer sampleBuffer: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .audio, CMSampleBufferDataIsReady(sampleBuffer) else { return }
        guard let formatDescription = CMSampleBufferGetFormatDescription(sampleBuffer),
              let streamDescription = CMAudioFormatDescriptionGetStreamBasicDescription(formatDescription) else {
            return
        }
        let description = streamDescription.pointee
        let sourceChannels = max(1, Int(description.mChannelsPerFrame))
        let sourceRate = Int(description.mSampleRate)
        if !announcedFormat {
            announcedFormat = true
            sampleRate = sourceRate
            channels = sourceChannels
            emit(["type": "format", "sampleRate": sourceRate, "channels": sourceChannels,
                  "bits": Int(description.mBitsPerChannel), "flags": description.mFormatFlags])
        }

        var needed = 0
        _ = CMSampleBufferGetAudioBufferListWithRetainedBlockBuffer(
            sampleBuffer,
            bufferListSizeNeededOut: &needed,
            bufferListOut: nil,
            bufferListSize: 0,
            blockBufferAllocator: nil,
            blockBufferMemoryAllocator: nil,
            flags: 0,
            blockBufferOut: nil
        )
        guard needed > 0 else { return }

        let raw = UnsafeMutableRawPointer.allocate(
            byteCount: needed,
            alignment: MemoryLayout<AudioBufferList>.alignment
        )
        defer { raw.deallocate() }
        let listPointer = raw.bindMemory(to: AudioBufferList.self, capacity: 1)
        var blockBuffer: CMBlockBuffer?
        let status = CMSampleBufferGetAudioBufferListWithRetainedBlockBuffer(
            sampleBuffer,
            bufferListSizeNeededOut: nil,
            bufferListOut: listPointer,
            bufferListSize: needed,
            blockBufferAllocator: nil,
            blockBufferMemoryAllocator: nil,
            flags: 0,
            blockBufferOut: &blockBuffer
        )
        guard status == noErr else {
            emit(["type": "error", "code": "audio_buffer_failed", "message": "CMSampleBufferGetAudioBufferList failed: \(status)"])
            return
        }
        defer { _ = blockBuffer }

        let frameCount = Int(CMSampleBufferGetNumSamples(sampleBuffer))
        guard frameCount > 0 else { return }
        let buffers = UnsafeMutableAudioBufferListPointer(listPointer)
        guard let pcm = convert(buffers: buffers, description: description, frameCount: frameCount) else {
            return
        }
        output.write(pcm)
        bytesWritten += pcm.count
    }

    private func convert(
        buffers: UnsafeMutableAudioBufferListPointer,
        description: AudioStreamBasicDescription,
        frameCount: Int
    ) -> Data? {
        let isFloat = (description.mFormatFlags & kAudioFormatFlagIsFloat) != 0
        let isSigned = (description.mFormatFlags & kAudioFormatFlagIsSignedInteger) != 0
        let isNonInterleaved = (description.mFormatFlags & kAudioFormatFlagIsNonInterleaved) != 0
        let bits = Int(description.mBitsPerChannel)
        let channelCount = max(1, Int(description.mChannelsPerFrame))
        let bytesPerSample = max(1, bits / 8)

        var pcm = [Int16](repeating: 0, count: frameCount)

        func sampleValue(buffer: AudioBuffer, frame: Int, channel: Int) -> Float {
            guard let data = buffer.mData else { return 0 }
            let offset: Int
            if isNonInterleaved || channelCount == 1 {
                offset = frame * bytesPerSample
            } else {
                offset = (frame * channelCount + channel) * bytesPerSample
            }
            guard offset + bytesPerSample <= Int(buffer.mDataByteSize) else { return 0 }
            let pointer = data.advanced(by: offset)
            if isFloat && bits == 32 {
                let value = pointer.assumingMemoryBound(to: Float.self).pointee
                return value.isFinite ? value : 0
            }
            if isFloat && bits == 64 {
                let value = pointer.assumingMemoryBound(to: Double.self).pointee
                return value.isFinite ? Float(value) : 0
            }
            if isSigned && bits == 16 {
                return Float(pointer.assumingMemoryBound(to: Int16.self).pointee) / 32_768.0
            }
            if isSigned && bits == 32 {
                return Float(pointer.assumingMemoryBound(to: Int32.self).pointee) / 2_147_483_648.0
            }
            return 0
        }

        let usableChannels = min(channelCount, buffers.count)
        guard usableChannels > 0 else { return nil }
        for frame in 0..<frameCount {
            var sum: Float = 0
            for channel in 0..<usableChannels {
                sum += sampleValue(buffer: buffers[channel], frame: frame, channel: channel)
            }
            let mixed = max(-1.0, min(1.0, sum / Float(usableChannels)))
            pcm[frame] = Int16((mixed * 32_767.0).rounded())
        }

        return pcm.withUnsafeBufferPointer { Data(buffer: $0) }
    }
}

final class StopState: @unchecked Sendable {
    private let lock = NSLock()
    private var stopping = false
    private var requested = false

    /// Ask the capture loop to finish and mark the stream as intentionally stopping.
    func requestStop() {
        lock.lock()
        stopping = true
        requested = true
        lock.unlock()
    }

    /// Mark the stream as stopping without requesting the loop to end.
    func beginStop() {
        lock.lock()
        stopping = true
        lock.unlock()
    }

    var isStopping: Bool {
        lock.lock()
        defer { lock.unlock() }
        return stopping
    }

    var stopRequested: Bool {
        lock.lock()
        defer { lock.unlock() }
        return requested
    }
}

final class CaptureDelegate: NSObject, SCStreamDelegate {
    private let state: StopState

    init(state: StopState) {
        self.state = state
    }

    func stream(_ stream: SCStream, didStopWithError error: Error) {
        if state.isStopping {
            return
        }
        emit(["type": "error", "code": "capture_stopped", "message": error.localizedDescription])
        exit(exitCaptureFailed)
    }
}

@main
struct AudioCap {
    @MainActor
    static func main() async {
        let options = parseOptions(Array(CommandLine.arguments.dropFirst()))

        if options.requestPermission {
            let before = CGPreflightScreenCaptureAccess()
            let granted = before ? true : CGRequestScreenCaptureAccess()
            jsonLine(["grantedBefore": before, "granted": granted, "version": helperVersion])
            exit(granted ? 0 : exitPermissionMissing)
        }

        if options.probe {
            jsonLine(["granted": CGPreflightScreenCaptureAccess(), "version": helperVersion])
            exit(0)
        }

        guard CGPreflightScreenCaptureAccess() else {
            // Ask once so macOS shows the prompt. The permission often needs an
            // app restart before it becomes visible to this process.
            _ = CGRequestScreenCaptureAccess()
            fail(
                "screen_recording_denied",
                "Screen Recording permission is required to capture system audio. Grant it to Voicer in System Settings, then restart the app.",
                status: exitPermissionMissing
            )
        }

        let content: SCShareableContent
        do {
            content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
        } catch {
            fail("shareable_content_failed", "cannot enumerate displays: \(error.localizedDescription)")
        }

        if options.list {
            let displays: [[String: Any]] = content.displays.map {
                ["id": Int($0.displayID), "width": $0.width, "height": $0.height]
            }
            jsonLine(["displays": displays, "version": helperVersion])
            exit(0)
        }

        guard let display = content.displays.first(where: { $0.displayID == options.displayID })
                ?? content.displays.first else {
            fail("no_display", "no display available for audio capture", status: exitNoDisplay)
        }

        let filter = SCContentFilter(display: display, excludingApplications: [], exceptingWindows: [])
        let configuration = SCStreamConfiguration()
        // Audio is the payload; a 2x2 @1fps video stream keeps ScreenCaptureKit happy.
        configuration.width = 2
        configuration.height = 2
        configuration.minimumFrameInterval = CMTime(value: 1, timescale: 1)
        configuration.queueDepth = 3
        configuration.showsCursor = false
        configuration.capturesAudio = true
        configuration.excludesCurrentProcessAudio = true
        configuration.sampleRate = options.sampleRate
        configuration.channelCount = options.channelCount

        let writer = PCMWriter()
        let stopState = StopState()
        let delegate = CaptureDelegate(state: stopState)
        let stream = SCStream(filter: filter, configuration: configuration, delegate: delegate)
        let audioQueue = DispatchQueue(label: "dev.north.voicer.audiocap", qos: .userInitiated)
        do {
            try stream.addStreamOutput(writer, type: .audio, sampleHandlerQueue: audioQueue)
            try await stream.startCapture()
        } catch {
            fail("capture_start_failed", "cannot start audio capture: \(error.localizedDescription)")
        }

        emit([
            "type": "ready",
            "version": helperVersion,
            "sampleRate": options.sampleRate,
            "channels": options.channelCount,
            "displayId": Int(display.displayID),
            "displayWidth": display.width,
            "displayHeight": display.height,
        ])

        let controlQueue = DispatchQueue(label: "dev.north.voicer.audiocap.control")
        let signalSources = [SIGINT, SIGTERM].map { signalNumber -> DispatchSourceSignal in
            signal(signalNumber, SIG_IGN)
            let source = DispatchSource.makeSignalSource(signal: signalNumber, queue: controlQueue)
            source.setEventHandler {
                // Signal-based stop is a fallback; mark the stream as shutting
                // down before SCK reports the interruption.
                stopState.requestStop()
            }
            source.resume()
            return source
        }
        defer { signalSources.forEach { $0.cancel() } }

        // Closing stdin is the normal stop path used by the Go supervisor.
        // Only pipes are treated as a control channel: when run from a terminal
        // or with /dev/null, an immediate EOF must not stop the capture.
        var stdinStat = stat()
        let stdinIsPipe = fstat(STDIN_FILENO, &stdinStat) == 0
            && (stdinStat.st_mode & mode_t(S_IFMT)) == mode_t(S_IFIFO)
        var stdinSource: DispatchSourceRead?
        if stdinIsPipe {
            let source = DispatchSource.makeReadSource(fileDescriptor: STDIN_FILENO, queue: controlQueue)
            source.setEventHandler {
                var byte: UInt8 = 0
                if read(STDIN_FILENO, &byte, 1) <= 0 {
                    stopState.requestStop()
                    source.cancel()
                }
            }
            source.resume()
            stdinSource = source
        }
        defer { stdinSource?.cancel() }

        let startedAt = Date()
        while !stopState.stopRequested {
            if options.seconds > 0, Date().timeIntervalSince(startedAt) >= options.seconds { break }
            try? await Task.sleep(nanoseconds: 100_000_000)
        }

        stopState.beginStop()
        try? await stream.stopCapture()
        emit(["type": "stopped", "bytes": writer.bytesWritten])
        exit(0)    }
}
