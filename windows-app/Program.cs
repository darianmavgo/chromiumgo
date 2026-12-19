// ChromiumGo Windows 11 Native WPF XAML Host (GoDeep binary protobuf hostipc + Go-emitted XAML).
//
// Zero external SDKs / NuGet packages required: compiles with Windows 11's built-in csc.exe.
// Wire format matches ipc/hostipc/hostipc.proto (modeled on github.com/darianmavgo/godeep/pkg/hostipc):
//   [uint32be Length][uint32be StreamID][uint8 Kind][Protobuf Payload]
//   Kind: 1=Request, 2=Response, 3=Data, 4=Resize, 5=Cancel, 6=Close
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Threading;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using System.Windows.Markup;
using System.Windows.Media;
using System.Windows.Media.Imaging;

namespace ChromiumGo.Win11
{
    public static class Program
    {
        [STAThread]
        public static int Main(string[] args)
        {
            string enginePath = null;
            string initialUrl = "";
            string shotPath = null;
            int waitMs = 1500;
            bool smokeTest = false;

            for (int i = 0; i < args.Length; i++)
            {
                if (args[i] == "--engine" && i + 1 < args.Length)
                    enginePath = args[++i];
                else if (args[i] == "--url" && i + 1 < args.Length)
                    initialUrl = args[++i];
                else if (args[i] == "--shot" && i + 1 < args.Length)
                    shotPath = args[++i];
                else if (args[i] == "--wait-ms" && i + 1 < args.Length)
                    int.TryParse(args[++i], out waitMs);
                else if (args[i] == "--smoke-test")
                    smokeTest = true;
                else if (!args[i].StartsWith("-") && string.IsNullOrEmpty(initialUrl))
                    initialUrl = args[i];
            }

            if (string.IsNullOrEmpty(enginePath))
            {
                string exeDir = AppDomain.CurrentDomain.BaseDirectory;
                string candidate = Path.Combine(exeDir, "chromiumgo-engine.exe");
                enginePath = File.Exists(candidate)
                    ? candidate
                    : Path.Combine(exeDir, "..", "..", "bin", "windows-amd64", "chromiumgo-engine.exe");
            }

            var app = new Application();
            var win = new BrowserWindow(enginePath, initialUrl, smokeTest, shotPath, waitMs);
            if (smokeTest)
                return win.RunSmokeTest();
            app.Run(win);
            return 0;
        }
    }

    // ---- Spec-compliant proto3 binary wire codec (matching ipc/hostipc/hostipc.proto) ----

    internal sealed class PbWriter
    {
        private readonly MemoryStream _ms = new MemoryStream();

        private void WriteVarint(ulong v)
        {
            while (v >= 0x80)
            {
                _ms.WriteByte((byte)((v & 0x7F) | 0x80));
                v >>= 7;
            }
            _ms.WriteByte((byte)v);
        }

        private void WriteTag(int field, int wireType) { WriteVarint((ulong)((field << 3) | wireType)); }

        public void WriteString(int field, string s)
        {
            if (string.IsNullOrEmpty(s)) return;
            byte[] b = Encoding.UTF8.GetBytes(s);
            WriteTag(field, 2);
            WriteVarint((ulong)b.Length);
            _ms.Write(b, 0, b.Length);
        }

        public void WriteBytes(int field, byte[] b)
        {
            if (b == null || b.Length == 0) return;
            WriteTag(field, 2);
            WriteVarint((ulong)b.Length);
            _ms.Write(b, 0, b.Length);
        }

        public void WriteBool(int field, bool v)
        {
            if (!v) return;
            WriteTag(field, 0);
            _ms.WriteByte(1);
        }

        public void WriteInt32(int field, int v)
        {
            if (v == 0) return;
            WriteTag(field, 0);
            WriteVarint((ulong)v);
        }

        public void WriteDouble(int field, double v)
        {
            if (v == 0.0) return;
            WriteTag(field, 1);
            byte[] b = BitConverter.GetBytes(v);
            if (!BitConverter.IsLittleEndian) Array.Reverse(b);
            _ms.Write(b, 0, 8);
        }

        public byte[] ToArray() { return _ms.ToArray(); }
    }

    internal struct PbReader
    {
        private readonly byte[] _buf;
        private int _pos;

        public PbReader(byte[] buf)
        {
            _buf = buf ?? new byte[0];
            _pos = 0;
        }

        public bool NextTag(out int field, out int wireType)
        {
            if (_pos >= _buf.Length)
            {
                field = 0;
                wireType = 0;
                return false;
            }
            ulong tag = ReadVarint();
            field = (int)(tag >> 3);
            wireType = (int)(tag & 7);
            return true;
        }

        public ulong ReadVarint()
        {
            ulong result = 0;
            int shift = 0;
            while (_pos < _buf.Length)
            {
                byte b = _buf[_pos++];
                result |= (ulong)(b & 0x7F) << shift;
                if ((b & 0x80) == 0) return result;
                shift += 7;
            }
            throw new EndOfStreamException("truncated protobuf varint");
        }

        public byte[] ReadBytes()
        {
            int len = (int)ReadVarint();
            byte[] dst = new byte[len];
            Buffer.BlockCopy(_buf, _pos, dst, 0, len);
            _pos += len;
            return dst;
        }

        public string ReadString() { return Encoding.UTF8.GetString(ReadBytes()); }

        public void Skip(int wireType)
        {
            switch (wireType)
            {
                case 0: ReadVarint(); break;
                case 1: _pos += 8; break;
                case 2: _pos += (int)ReadVarint(); break;
                case 5: _pos += 4; break;
                default: throw new InvalidDataException("unknown protobuf wire type " + wireType);
            }
        }
    }

    internal sealed class PbResponse
    {
        public bool Ok;
        public byte[] Result;
        public string Error;

        public static PbResponse Parse(byte[] buf)
        {
            var r = new PbResponse();
            var rd = new PbReader(buf);
            int f, wt;
            while (rd.NextTag(out f, out wt))
            {
                if (f == 1 && wt == 0) r.Ok = rd.ReadVarint() != 0;
                else if (f == 2 && wt == 2) r.Result = rd.ReadBytes();
                else if (f == 3 && wt == 2) r.Error = rd.ReadString();
                else rd.Skip(wt);
            }
            return r;
        }
    }

    internal sealed class PbUIViewFrame
    {
        public ulong Version;
        public bool Full;
        public string Markup;
        public string Error;

        public static PbUIViewFrame Parse(byte[] buf)
        {
            var m = new PbUIViewFrame();
            var rd = new PbReader(buf);
            int f, wt;
            while (rd.NextTag(out f, out wt))
            {
                if (f == 1 && wt == 0) m.Version = rd.ReadVarint();
                else if (f == 2 && wt == 0) m.Full = rd.ReadVarint() != 0;
                else if (f == 3 && wt == 2) m.Markup = rd.ReadString();
                else if (f == 5 && wt == 2) m.Error = rd.ReadString();
                else rd.Skip(wt);
            }
            return m;
        }
    }

    internal sealed class PbFrameNotice
    {
        public string Path;
        public int Width;
        public int Height;
        public int Stride;
        public ulong Seq;

        public static PbFrameNotice Parse(byte[] buf)
        {
            var m = new PbFrameNotice();
            var rd = new PbReader(buf);
            int f, wt;
            while (rd.NextTag(out f, out wt))
            {
                if (f == 1 && wt == 2) m.Path = rd.ReadString();
                else if (f == 2 && wt == 0) m.Width = (int)rd.ReadVarint();
                else if (f == 3 && wt == 0) m.Height = (int)rd.ReadVarint();
                else if (f == 4 && wt == 0) m.Stride = (int)rd.ReadVarint();
                else if (f == 5 && wt == 0) m.Seq = rd.ReadVarint();
                else rd.Skip(wt);
            }
            return m;
        }
    }

    // ---- GoDeep-style 9-byte multiplexed binary protobuf hostipc client ----

    internal sealed class HostIpcClient : IDisposable
    {
        private const byte KindRequest = 1;
        private const byte KindResponse = 2;
        private const byte KindData = 3;
        private const byte KindCancel = 5;

        private readonly Process _proc;
        private readonly Stream _stdin;
        private readonly Stream _stdout;
        private readonly object _writeLock = new object();
        private readonly object _streamLock = new object();
        private readonly Dictionary<uint, ManualResetEventSlim> _respWaiters = new Dictionary<uint, ManualResetEventSlim>();
        private readonly Dictionary<uint, PbResponse> _responses = new Dictionary<uint, PbResponse>();
        private readonly Dictionary<uint, Action<byte[]>> _dataHandlers = new Dictionary<uint, Action<byte[]>>();
        private int _nextStreamId = 0;
        private volatile bool _closed;

        public HostIpcClient(string enginePath, string initialUrl)
        {
            string args = "--hostipc-stdio --scale 1";
            if (!string.IsNullOrEmpty(initialUrl))
                args += " --url \"" + initialUrl.Replace("\"", "\\\"") + "\"";

            _proc = new Process
            {
                StartInfo = new ProcessStartInfo
                {
                    FileName = enginePath,
                    Arguments = args,
                    UseShellExecute = false,
                    RedirectStandardInput = true,
                    RedirectStandardOutput = true,
                    RedirectStandardError = false,
                    CreateNoWindow = true
                }
            };
            if (!_proc.Start())
                throw new InvalidOperationException("Failed to start " + enginePath);

            _stdin = _proc.StandardInput.BaseStream;
            _stdout = _proc.StandardOutput.BaseStream;

            var reader = new Thread(ReadLoop) { IsBackground = true, Name = "hostipc-reader" };
            reader.Start();
        }

        public PbResponse Call(string method, byte[] paramBytes, Action<byte[]> onData = null, int timeoutMs = 15000)
        {
            uint streamId = (uint)Interlocked.Increment(ref _nextStreamId);
            var ev = new ManualResetEventSlim(false);
            lock (_streamLock)
            {
                _respWaiters[streamId] = ev;
                if (onData != null) _dataHandlers[streamId] = onData;
            }

            var w = new PbWriter();
            w.WriteString(1, method);
            w.WriteBytes(2, paramBytes);
            WriteFrame(streamId, KindRequest, w.ToArray());

            if (!ev.Wait(timeoutMs))
            {
                lock (_streamLock) { _respWaiters.Remove(streamId); _dataHandlers.Remove(streamId); }
                throw new TimeoutException("hostipc call timed out: " + method);
            }

            PbResponse resp;
            lock (_streamLock)
            {
                _respWaiters.Remove(streamId);
                _responses.TryGetValue(streamId, out resp);
                _responses.Remove(streamId);
            }
            if (resp == null) throw new IOException("hostipc closed during " + method);
            if (!resp.Ok) throw new InvalidOperationException("Engine error (" + method + "): " + resp.Error);
            return resp;
        }

        private void WriteFrame(uint streamId, byte kind, byte[] payload)
        {
            int len = payload == null ? 0 : payload.Length;
            byte[] hdr = new byte[9];
            hdr[0] = (byte)((len >> 24) & 0xFF);
            hdr[1] = (byte)((len >> 16) & 0xFF);
            hdr[2] = (byte)((len >> 8) & 0xFF);
            hdr[3] = (byte)(len & 0xFF);
            hdr[4] = (byte)((streamId >> 24) & 0xFF);
            hdr[5] = (byte)((streamId >> 16) & 0xFF);
            hdr[6] = (byte)((streamId >> 8) & 0xFF);
            hdr[7] = (byte)(streamId & 0xFF);
            hdr[8] = kind;

            lock (_writeLock)
            {
                if (_closed) return;
                _stdin.Write(hdr, 0, 9);
                if (len > 0) _stdin.Write(payload, 0, len);
                _stdin.Flush();
            }
        }

        private static bool ReadExact(Stream s, byte[] buf, int count)
        {
            int off = 0;
            while (off < count)
            {
                int n = s.Read(buf, off, count - off);
                if (n <= 0) return false;
                off += n;
            }
            return true;
        }

        private void ReadLoop()
        {
            byte[] hdr = new byte[9];
            try
            {
                while (!_closed)
                {
                    if (!ReadExact(_stdout, hdr, 9)) break;
                    int len = (hdr[0] << 24) | (hdr[1] << 16) | (hdr[2] << 8) | hdr[3];
                    uint streamId = (uint)((hdr[4] << 24) | (hdr[5] << 16) | (hdr[6] << 8) | hdr[7]);
                    byte kind = hdr[8];
                    if (len < 0 || len > 16 * 1024 * 1024) break;

                    byte[] payload = len > 0 ? new byte[len] : new byte[0];
                    if (len > 0 && !ReadExact(_stdout, payload, len)) break;

                    if (kind == KindResponse)
                    {
                        var resp = PbResponse.Parse(payload);
                        ManualResetEventSlim ev;
                        lock (_streamLock)
                        {
                            _responses[streamId] = resp;
                            _respWaiters.TryGetValue(streamId, out ev);
                        }
                        if (ev != null) ev.Set();
                    }
                    else if (kind == KindData)
                    {
                        Action<byte[]> handler;
                        lock (_streamLock) { _dataHandlers.TryGetValue(streamId, out handler); }
                        if (handler != null) handler(payload);
                    }
                }
            }
            catch { }
            finally
            {
                lock (_streamLock)
                {
                    foreach (var kv in _respWaiters) kv.Value.Set();
                }
            }
        }

        public void Dispose()
        {
            _closed = true;
            try { _stdin.Close(); } catch { }
            try { if (!_proc.WaitForExit(1500)) _proc.Kill(); } catch { }
            try { _proc.Dispose(); } catch { }
        }
    }

    internal sealed class BrowserWindow : Window
    {
        private readonly string _enginePath;
        private readonly string _initialUrl;
        private readonly bool _smokeTest;
        private readonly string _shotPath;
        private readonly int _shotWaitMs;
        private HostIpcClient _client;
        private FrameworkElement _xamlRoot;
        private Image _viewportImage;
        private Border _viewportHost;
        private WriteableBitmap _bitmap;
        private byte[] _bgraBuf;
        private int _lastResizeW;
        private int _lastResizeH;
        private bool _shotScheduled;
        private readonly ManualResetEventSlim _firstView = new ManualResetEventSlim(false);
        private readonly ManualResetEventSlim _firstFrame = new ManualResetEventSlim(false);
        private string _smokeXaml;

        public BrowserWindow(string enginePath, string initialUrl, bool smokeTest, string shotPath, int shotWaitMs)
        {
            _enginePath = enginePath;
            _initialUrl = initialUrl;
            _smokeTest = smokeTest;
            _shotPath = shotPath;
            _shotWaitMs = shotWaitMs > 0 ? shotWaitMs : 1500;

            Title = "ChromiumGo (Windows 11 Protobuf + XAML)";
            Width = 1200;
            Height = 800;
            Background = new SolidColorBrush(Color.FromRgb(0x1E, 0x1E, 0x1E));
            TryLoadWindowIcon();

            AddHandler(ButtonBase.ClickEvent, new RoutedEventHandler(OnAnyButtonClick));
            PreviewKeyDown += OnPreviewKeyDown;
            Loaded += OnLoaded;
            Closed += OnClosed;
        }

        private void TryLoadWindowIcon()
        {
            try
            {
                string exeDir = AppDomain.CurrentDomain.BaseDirectory;
                string[] candidates = new[]
                {
                    Path.Combine(exeDir, "ChromiumGo.ico"),
                    Path.Combine(exeDir, "..", "..", "assets", "logo.png")
                };
                foreach (string p in candidates)
                {
                    if (File.Exists(p))
                    {
                        Icon = BitmapFrame.Create(new Uri(Path.GetFullPath(p), UriKind.Absolute));
                        return;
                    }
                }
            }
            catch { }
        }

        public int RunSmokeTest()
        {
            try
            {
                StartEngineAndSubscribe();
                if (!_firstView.Wait(10000))
                {
                    Console.Error.WriteLine("smoke-test: timed out waiting for protobuf UIViewFrame");
                    return 1;
                }
                var parsed = XamlReader.Parse(_smokeXaml) as FrameworkElement;
                if (parsed == null)
                {
                    Console.Error.WriteLine("smoke-test: XamlReader.Parse returned null");
                    return 1;
                }
                if (!_firstFrame.Wait(10000))
                {
                    Console.Error.WriteLine("smoke-test: timed out waiting for protobuf FrameNotice");
                    return 1;
                }
                Console.WriteLine("smoke-test: OK (binary protobuf hostipc ping + streamed XAML parsed + RGBA FrameNotice received)");
                return 0;
            }
            catch (Exception ex)
            {
                Console.Error.WriteLine("smoke-test: FAILED: " + ex);
                return 1;
            }
            finally
            {
                if (_client != null) _client.Dispose();
            }
        }

        private void OnLoaded(object sender, RoutedEventArgs e)
        {
            try
            {
                StartEngineAndSubscribe();
            }
            catch (Exception ex)
            {
                MessageBox.Show("Failed to start ChromiumGo engine:\n" + ex.Message, "ChromiumGo", MessageBoxButton.OK, MessageBoxImage.Error);
                Close();
            }
        }

        private void StartEngineAndSubscribe()
        {
            _client = new HostIpcClient(_enginePath, _initialUrl);
            _client.Call("ping", null);

            // Stream 1: ui.view (protobuf UIViewFrame with Go-emitted WPF XAML)
            var vp = new PbWriter();
            vp.WriteString(1, "browser");
            vp.WriteString(2, "xaml");
            _client.Call("ui.view", vp.ToArray(), payload =>
            {
                var vf = PbUIViewFrame.Parse(payload);
                if (string.IsNullOrEmpty(vf.Markup)) return;
                _smokeXaml = vf.Markup;
                _firstView.Set();
                if (!_smokeTest)
                    Dispatcher.BeginInvoke(new Action(() => ApplyXaml(vf.Markup)));
            });

            // Stream 2: frame.subscribe (protobuf FrameNotice with double-buffered RGBA path)
            _client.Call("frame.subscribe", null, payload =>
            {
                var fn = PbFrameNotice.Parse(payload);
                _firstFrame.Set();
                if (!_smokeTest)
                    Dispatcher.BeginInvoke(new Action(() => RenderFrame(fn)));
            });
        }

        private void ApplyXaml(string xaml)
        {
            bool omniboxFocused = false;
            string omniboxDraft = null;
            if (_xamlRoot != null)
            {
                var oldBox = _xamlRoot.FindName("omnibox") as TextBox;
                if (oldBox != null && oldBox.IsKeyboardFocusWithin)
                {
                    omniboxFocused = true;
                    omniboxDraft = oldBox.Text;
                }
            }

            var parsed = XamlReader.Parse(xaml) as FrameworkElement;
            if (parsed == null) return;

            _xamlRoot = parsed;
            string winTitle = _xamlRoot.Tag as string;
            if (!string.IsNullOrEmpty(winTitle))
                Title = winTitle;
            _viewportImage = _xamlRoot.FindName("viewport_image") as Image;
            _viewportHost = _xamlRoot.FindName("viewport_host") as Border;

            if (_viewportImage != null && _bitmap != null)
                _viewportImage.Source = _bitmap;

            if (_viewportHost != null)
            {
                _viewportHost.MouseLeftButtonDown += OnViewportMouseDown;
                _viewportHost.MouseMove += OnViewportMouseMove;
                _viewportHost.MouseWheel += OnViewportMouseWheel;
                _viewportHost.SizeChanged += OnViewportSizeChanged;
                _viewportHost.PreviewTextInput += OnViewportTextInput;
                _viewportHost.PreviewKeyDown += OnViewportKeyDown;
            }

            var newBox = _xamlRoot.FindName("omnibox") as TextBox;
            if (newBox != null)
            {
                newBox.KeyDown += OnOmniboxKeyDown;
                if (omniboxFocused)
                {
                    newBox.Text = omniboxDraft;
                    newBox.Focus();
                    newBox.CaretIndex = newBox.Text.Length;
                }
            }

            Content = _xamlRoot;
        }

        private void RenderFrame(PbFrameNotice fn)
        {
            if (_viewportImage == null || string.IsNullOrEmpty(fn.Path) || fn.Width <= 0 || fn.Height <= 0 || !File.Exists(fn.Path))
                return;

            try
            {
                byte[] rgba = File.ReadAllBytes(fn.Path);
                int need = fn.Width * fn.Height * 4;
                if (rgba.Length < need) return;

                if (_bgraBuf == null || _bgraBuf.Length < need)
                    _bgraBuf = new byte[need];

                for (int i = 0; i < need; i += 4)
                {
                    _bgraBuf[i] = rgba[i + 2];
                    _bgraBuf[i + 1] = rgba[i + 1];
                    _bgraBuf[i + 2] = rgba[i];
                    _bgraBuf[i + 3] = rgba[i + 3];
                }

                if (_bitmap == null || _bitmap.PixelWidth != fn.Width || _bitmap.PixelHeight != fn.Height)
                {
                    _bitmap = new WriteableBitmap(fn.Width, fn.Height, 96, 96, PixelFormats.Bgra32, null);
                    _viewportImage.Source = _bitmap;
                }
                _bitmap.WritePixels(new Int32Rect(0, 0, fn.Width, fn.Height), _bgraBuf, fn.Width * 4, 0);
                if (!string.IsNullOrEmpty(_shotPath) && !_shotScheduled)
                {
                    _shotScheduled = true;
                    ThreadPool.QueueUserWorkItem(_ =>
                    {
                        Thread.Sleep(_shotWaitMs);
                        Dispatcher.BeginInvoke(new Action(CaptureShotAndClose));
                    });
                }
            }
            catch { }
        }

        private void CaptureShotAndClose()
        {
            try
            {
                FrameworkElement target = _xamlRoot ?? (FrameworkElement)this;
                target.UpdateLayout();
                int w = Math.Max(1, (int)Math.Round(target.ActualWidth));
                int h = Math.Max(1, (int)Math.Round(target.ActualHeight));
                var rtb = new RenderTargetBitmap(w, h, 96, 96, PixelFormats.Pbgra32);
                rtb.Render(target);
                string dir = Path.GetDirectoryName(Path.GetFullPath(_shotPath));
                if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
                var enc = new PngBitmapEncoder();
                enc.Frames.Add(BitmapFrame.Create(rtb));
                using (var fs = File.Open(_shotPath, FileMode.Create, FileAccess.Write))
                {
                    enc.Save(fs);
                }
            }
            catch (Exception ex)
            {
                Console.Error.WriteLine("shot failed: " + ex);
            }
            finally
            {
                Close();
            }
        }

        private void SendInputAsync(string id, string evName, string val = "")
        {
            if (_client == null || string.IsNullOrEmpty(id)) return;
            var w = new PbWriter();
            w.WriteString(1, "browser");
            w.WriteString(2, id);
            w.WriteString(3, evName);
            w.WriteString(4, val);
            byte[] payload = w.ToArray();
            ThreadPool.QueueUserWorkItem(_ => { try { _client.Call("ui.input", payload); } catch { } });
        }

        private void OnAnyButtonClick(object sender, RoutedEventArgs e)
        {
            var btn = e.OriginalSource as FrameworkElement;
            if (btn == null || string.IsNullOrEmpty(btn.Name)) return;

            string val = "";
            if (btn.Name == "nav_go" && _xamlRoot != null)
            {
                var box = _xamlRoot.FindName("omnibox") as TextBox;
                if (box != null) val = box.Text;
            }
            SendInputAsync(btn.Name, "click", val);
        }

        private void OnOmniboxKeyDown(object sender, KeyEventArgs e)
        {
            if (e.Key == Key.Enter)
            {
                var box = sender as TextBox;
                if (box != null)
                {
                    e.Handled = true;
                    SendInputAsync("omnibox", "submit", box.Text);
                }
            }
        }

        private void OnPreviewKeyDown(object sender, KeyEventArgs e)
        {
            if ((Keyboard.Modifiers & ModifierKeys.Control) != 0)
            {
                if (e.Key == Key.L && _xamlRoot != null)
                {
                    var box = _xamlRoot.FindName("omnibox") as TextBox;
                    if (box != null) { box.Focus(); box.SelectAll(); e.Handled = true; }
                }
                else if (e.Key == Key.T) { SendInputAsync("tab_new", "click"); e.Handled = true; }
                else if (e.Key == Key.R) { SendInputAsync("nav_reload", "click"); e.Handled = true; }
            }
            else if (e.Key == Key.F5)
            {
                SendInputAsync("nav_reload", "click");
                e.Handled = true;
            }
        }

        private void OnViewportMouseDown(object sender, MouseButtonEventArgs e)
        {
            if (_client == null || _viewportHost == null) return;
            _viewportHost.Focus();
            Point pt = e.GetPosition(_viewportHost);
            var w = new PbWriter();
            w.WriteDouble(1, pt.X);
            w.WriteDouble(2, pt.Y);
            w.WriteInt32(3, 0);
            byte[] payload = w.ToArray();
            ThreadPool.QueueUserWorkItem(_ => { try { _client.Call("input.click", payload); } catch { } });
        }

        private void SendKeyAsync(string name, string rune, bool ctrl, bool alt, bool shift)
        {
            if (_client == null) return;
            var w = new PbWriter();
            w.WriteString(1, name);
            w.WriteString(2, rune);
            w.WriteBool(3, ctrl);
            w.WriteBool(4, alt);
            w.WriteBool(5, shift);
            byte[] payload = w.ToArray();
            ThreadPool.QueueUserWorkItem(_ => { try { _client.Call("input.key", payload); } catch { } });
        }

        private void OnViewportTextInput(object sender, TextCompositionEventArgs e)
        {
            if (_client == null || string.IsNullOrEmpty(e.Text)) return;
            if (e.Text.Length == 1 && e.Text[0] < 0x20) return; // handled in KeyDown
            e.Handled = true;
            foreach (char ch in e.Text)
                SendKeyAsync("", ch.ToString(), false, false, false);
        }

        private void OnViewportKeyDown(object sender, KeyEventArgs e)
        {
            if (_client == null) return;
            bool ctrl = (Keyboard.Modifiers & ModifierKeys.Control) != 0;
            bool alt = (Keyboard.Modifiers & ModifierKeys.Alt) != 0;
            bool shift = (Keyboard.Modifiers & ModifierKeys.Shift) != 0;

            if (alt && (e.Key == Key.A || e.SystemKey == Key.A))
            {
                e.Handled = true;
                ThreadPool.QueueUserWorkItem(_ => { try { _client.Call("autofill.apply_top", null); } catch { } });
                return;
            }

            if (ctrl && e.Key == Key.V)
            {
                try
                {
                    if (Clipboard.ContainsText())
                    {
                        string txt = Clipboard.GetText();
                        var pw = new PbWriter();
                        pw.WriteString(1, txt);
                        byte[] pbytes = pw.ToArray();
                        ThreadPool.QueueUserWorkItem(_ => { try { _client.Call("input.paste", pbytes); } catch { } });
                        e.Handled = true;
                    }
                }
                catch { }
                return;
            }

            string name = null;
            switch (e.Key)
            {
                case Key.Return: name = "Enter"; break;
                case Key.Back: name = "Backspace"; break;
                case Key.Delete: name = "Delete"; break;
                case Key.Tab: name = "Tab"; break;
                case Key.Escape: name = "Escape"; break;
                case Key.Left: name = "ArrowLeft"; break;
                case Key.Right: name = "ArrowRight"; break;
                case Key.Up: name = "ArrowUp"; break;
                case Key.Down: name = "ArrowDown"; break;
                case Key.Home: name = "Home"; break;
                case Key.End: name = "End"; break;
                case Key.PageUp: name = "PageUp"; break;
                case Key.PageDown: name = "PageDown"; break;
                case Key.Space:
                    e.Handled = true;
                    SendKeyAsync(" ", " ", ctrl, alt, shift);
                    return;
            }
            if (name != null)
            {
                e.Handled = true;
                SendKeyAsync(name, "", ctrl, alt, shift);
            }
        }

        private void OnViewportMouseMove(object sender, MouseEventArgs e)
        {
            if (_client == null || _viewportHost == null) return;
            Point pt = e.GetPosition(_viewportHost);
            var w = new PbWriter();
            w.WriteDouble(1, pt.X);
            w.WriteDouble(2, pt.Y);
            byte[] payload = w.ToArray();
            ThreadPool.QueueUserWorkItem(_ => { try { _client.Call("input.hover", payload); } catch { } });
        }

        private void OnViewportMouseWheel(object sender, MouseWheelEventArgs e)
        {
            if (_client == null) return;
            var w = new PbWriter();
            w.WriteDouble(1, 0.0);
            w.WriteDouble(2, -e.Delta * 0.5);
            byte[] payload = w.ToArray();
            ThreadPool.QueueUserWorkItem(_ => { try { _client.Call("input.scroll", payload); } catch { } });
        }

        private void OnViewportSizeChanged(object sender, SizeChangedEventArgs e)
        {
            if (_client == null) return;
            int width = (int)Math.Round(e.NewSize.Width);
            int height = (int)Math.Round(e.NewSize.Height);
            if (width < 100 || height < 100 || (width == _lastResizeW && height == _lastResizeH)) return;
            _lastResizeW = width;
            _lastResizeH = height;
            var w = new PbWriter();
            w.WriteInt32(1, width);
            w.WriteInt32(2, height);
            w.WriteDouble(3, 1.0);
            byte[] payload = w.ToArray();
            ThreadPool.QueueUserWorkItem(_ => { try { _client.Call("viewport.resize", payload); } catch { } });
        }

        private void OnClosed(object sender, EventArgs e)
        {
            if (_client != null) _client.Dispose();
        }
    }
}
