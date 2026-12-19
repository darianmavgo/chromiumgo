// ChromiumGo Windows 11 Native WPF XAML Host (GoDeep UILink + Go-emitted XAML).
//
// Zero external SDKs required: compiles with Windows 11's built-in .NET 4.x csc.exe.
// Spawns chromiumgo-engine.exe --ui-stdio, receives Go-emitted WPF XAML via ui.view,
// loads it with XamlReader.Parse, blits double-buffered RGBA frames into viewport_image,
// and routes native WPF events back to Go via ui.input / input.*.
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Threading;
using System.Web.Script.Serialization;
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
            bool smokeTest = false;

            for (int i = 0; i < args.Length; i++)
            {
                if (args[i] == "--engine" && i + 1 < args.Length)
                    enginePath = args[++i];
                else if (args[i] == "--url" && i + 1 < args.Length)
                    initialUrl = args[++i];
                else if (args[i] == "--smoke-test")
                    smokeTest = true;
                else if (!args[i].StartsWith("-") && string.IsNullOrEmpty(initialUrl))
                    initialUrl = args[i];
            }

            if (string.IsNullOrEmpty(enginePath))
            {
                string exeDir = AppDomain.CurrentDomain.BaseDirectory;
                string candidate = Path.Combine(exeDir, "chromiumgo-engine.exe");
                if (File.Exists(candidate))
                    enginePath = candidate;
                else
                    enginePath = Path.Combine(exeDir, "..", "..", "bin", "windows-amd64", "chromiumgo-engine.exe");
            }

            var app = new Application();
            var win = new BrowserWindow(enginePath, initialUrl, smokeTest);
            if (smokeTest)
            {
                int code = win.RunSmokeTest();
                return code;
            }
            app.Run(win);
            return 0;
        }
    }

    internal sealed class UILinkClient : IDisposable
    {
        private readonly Process _proc;
        private readonly Stream _stdin;
        private readonly Stream _stdout;
        private readonly object _writeLock = new object();
        private readonly object _pendingLock = new object();
        private readonly Dictionary<long, ManualResetEventSlim> _waiters = new Dictionary<long, ManualResetEventSlim>();
        private readonly Dictionary<long, Dictionary<string, object>> _replies = new Dictionary<long, Dictionary<string, object>>();
        private readonly JavaScriptSerializer _json = new JavaScriptSerializer { MaxJsonLength = 16 * 1024 * 1024 };
        private long _nextId = 1;
        private volatile bool _closed;

        public event Action<string, Dictionary<string, object>> OnNotice;

        public UILinkClient(string enginePath, string initialUrl)
        {
            string args = "--ui-stdio --devtools-sock none --scale 1";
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

            var reader = new Thread(ReadLoop) { IsBackground = true, Name = "uilink-reader" };
            reader.Start();
        }

        public Dictionary<string, object> Call(string method, object paramObj, int timeoutMs = 15000)
        {
            long id = Interlocked.Increment(ref _nextId);
            var ev = new ManualResetEventSlim(false);
            lock (_pendingLock)
            {
                _waiters[id] = ev;
            }

            var msg = new Dictionary<string, object>
            {
                { "t", "call" },
                { "id", id },
                { "m", method }
            };
            if (paramObj != null)
                msg["p"] = paramObj;

            WriteFrame(msg);

            if (!ev.Wait(timeoutMs))
            {
                lock (_pendingLock) { _waiters.Remove(id); }
                throw new TimeoutException("UILink call timed out: " + method);
            }

            Dictionary<string, object> reply;
            lock (_pendingLock)
            {
                _waiters.Remove(id);
                _replies.TryGetValue(id, out reply);
                _replies.Remove(id);
            }
            if (reply == null)
                throw new IOException("UILink closed during " + method);
            if (reply.ContainsKey("e") && reply["e"] != null && !string.IsNullOrEmpty(reply["e"].ToString()))
                throw new InvalidOperationException("Engine error (" + method + "): " + reply["e"]);
            return reply.ContainsKey("r") ? reply["r"] as Dictionary<string, object> : null;
        }

        private void WriteFrame(Dictionary<string, object> msg)
        {
            byte[] payload = Encoding.UTF8.GetBytes(_json.Serialize(msg));
            byte[] header = new byte[4];
            header[0] = (byte)((payload.Length >> 24) & 0xFF);
            header[1] = (byte)((payload.Length >> 16) & 0xFF);
            header[2] = (byte)((payload.Length >> 8) & 0xFF);
            header[3] = (byte)(payload.Length & 0xFF);

            lock (_writeLock)
            {
                if (_closed) return;
                _stdin.Write(header, 0, 4);
                _stdin.Write(payload, 0, payload.Length);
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
            byte[] hdr = new byte[4];
            try
            {
                while (!_closed)
                {
                    if (!ReadExact(_stdout, hdr, 4)) break;
                    int len = (hdr[0] << 24) | (hdr[1] << 16) | (hdr[2] << 8) | hdr[3];
                    if (len <= 0 || len > 16 * 1024 * 1024) break;
                    byte[] payload = new byte[len];
                    if (!ReadExact(_stdout, payload, len)) break;

                    string json = Encoding.UTF8.GetString(payload);
                    var msg = _json.Deserialize<Dictionary<string, object>>(json);
                    if (msg == null || !msg.ContainsKey("t")) continue;

                    string t = Convert.ToString(msg["t"]);
                    if (t == "reply" && msg.ContainsKey("id"))
                    {
                        long id = Convert.ToInt64(msg["id"]);
                        ManualResetEventSlim ev;
                        lock (_pendingLock)
                        {
                            _replies[id] = msg;
                            _waiters.TryGetValue(id, out ev);
                        }
                        if (ev != null) ev.Set();
                    }
                    else if (t == "event")
                    {
                        string m = msg.ContainsKey("m") ? Convert.ToString(msg["m"]) : "";
                        var p = msg.ContainsKey("p") ? msg["p"] as Dictionary<string, object> : null;
                        var handler = OnNotice;
                        if (handler != null) handler(m, p);
                    }
                }
            }
            catch
            {
                // Engine exited or stream closed.
            }
            finally
            {
                lock (_pendingLock)
                {
                    foreach (var kv in _waiters) kv.Value.Set();
                }
            }
        }

        public void Dispose()
        {
            _closed = true;
            try { _stdin.Close(); } catch { }
            try
            {
                if (!_proc.WaitForExit(1500))
                    _proc.Kill();
            }
            catch { }
            try { _proc.Dispose(); } catch { }
        }
    }

    internal sealed class BrowserWindow : Window
    {
        private readonly string _enginePath;
        private readonly string _initialUrl;
        private readonly bool _smokeTest;
        private UILinkClient _client;
        private FrameworkElement _xamlRoot;
        private Image _viewportImage;
        private Border _viewportHost;
        private WriteableBitmap _bitmap;
        private byte[] _bgraBuf;
        private int _lastResizeW;
        private int _lastResizeH;
        private readonly ManualResetEventSlim _firstFrame = new ManualResetEventSlim(false);

        public BrowserWindow(string enginePath, string initialUrl, bool smokeTest)
        {
            _enginePath = enginePath;
            _initialUrl = initialUrl;
            _smokeTest = smokeTest;

            Title = "ChromiumGo (Windows 11 XAML)";
            Width = 1200;
            Height = 800;
            Background = new SolidColorBrush(Color.FromRgb(0x1E, 0x1E, 0x1E));

            AddHandler(ButtonBase.ClickEvent, new RoutedEventHandler(OnAnyButtonClick));
            PreviewKeyDown += OnPreviewKeyDown;
            Loaded += OnLoaded;
            Closed += OnClosed;
        }

        public int RunSmokeTest()
        {
            try
            {
                StartEngineAndLoadXAML();
                if (!_firstFrame.Wait(10000))
                {
                    Console.Error.WriteLine("smoke-test: timed out waiting for first frame notice");
                    return 1;
                }
                Console.WriteLine("smoke-test: OK (hello + ui.view XAML parsed + first RGBA frame received)");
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
                StartEngineAndLoadXAML();
            }
            catch (Exception ex)
            {
                MessageBox.Show("Failed to start ChromiumGo engine:\n" + ex.Message, "ChromiumGo", MessageBoxButton.OK, MessageBoxImage.Error);
                Close();
            }
        }

        private void StartEngineAndLoadXAML()
        {
            _client = new UILinkClient(_enginePath, _initialUrl);
            _client.OnNotice += OnEngineNotice;

            _client.Call("hello", new Dictionary<string, object>
            {
                { "proto", 1 },
                { "name", "chromiumgo-win11-xaml" },
                { "version", "0.2.0" }
            });

            var view = _client.Call("ui.view", new Dictionary<string, object> { { "format", "xaml" } });
            ApplyViewResult(view);
        }

        private void OnEngineNotice(string method, Dictionary<string, object> p)
        {
            if (method == "frame" && p != null)
            {
                _firstFrame.Set();
                if (_smokeTest) return;
                Dispatcher.BeginInvoke(new Action(() => RenderFrameNotice(p)));
            }
            else if (method == "state")
            {
                if (_smokeTest) return;
                ThreadPool.QueueUserWorkItem(_ =>
                {
                    try
                    {
                        var view = _client.Call("ui.view", new Dictionary<string, object> { { "format", "xaml" } });
                        Dispatcher.BeginInvoke(new Action(() => ApplyViewResult(view)));
                    }
                    catch { }
                });
            }
        }

        private void ApplyViewResult(Dictionary<string, object> view)
        {
            if (view == null || !view.ContainsKey("markup")) return;
            string xaml = Convert.ToString(view["markup"]);
            if (string.IsNullOrEmpty(xaml)) return;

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

        private void RenderFrameNotice(Dictionary<string, object> p)
        {
            if (_viewportImage == null) return;
            string path = p.ContainsKey("path") ? Convert.ToString(p["path"]) : "";
            int w = p.ContainsKey("width") ? Convert.ToInt32(p["width"]) : 0;
            int h = p.ContainsKey("height") ? Convert.ToInt32(p["height"]) : 0;
            if (string.IsNullOrEmpty(path) || w <= 0 || h <= 0 || !File.Exists(path)) return;

            try
            {
                byte[] rgba = File.ReadAllBytes(path);
                int need = w * h * 4;
                if (rgba.Length < need) return;

                if (_bgraBuf == null || _bgraBuf.Length < need)
                    _bgraBuf = new byte[need];

                // Convert RGBA8 -> BGRA8 for WPF WriteableBitmap
                for (int i = 0; i < need; i += 4)
                {
                    _bgraBuf[i] = rgba[i + 2];     // B
                    _bgraBuf[i + 1] = rgba[i + 1]; // G
                    _bgraBuf[i + 2] = rgba[i];     // R
                    _bgraBuf[i + 3] = rgba[i + 3]; // A
                }

                if (_bitmap == null || _bitmap.PixelWidth != w || _bitmap.PixelHeight != h)
                {
                    _bitmap = new WriteableBitmap(w, h, 96, 96, PixelFormats.Bgra32, null);
                    _viewportImage.Source = _bitmap;
                }
                _bitmap.WritePixels(new Int32Rect(0, 0, w, h), _bgraBuf, w * 4, 0);
            }
            catch { }
        }

        private void SendInputAsync(string target, string evName, string val = "")
        {
            if (_client == null || string.IsNullOrEmpty(target)) return;
            ThreadPool.QueueUserWorkItem(_ =>
            {
                try
                {
                    var view = _client.Call("ui.input", new Dictionary<string, object>
                    {
                        { "target", target },
                        { "event", evName },
                        { "value", val }
                    });
                    Dispatcher.BeginInvoke(new Action(() => ApplyViewResult(view)));
                }
                catch { }
            });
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
                else if (e.Key == Key.T)
                {
                    SendInputAsync("tab_new", "click");
                    e.Handled = true;
                }
                else if (e.Key == Key.R)
                {
                    SendInputAsync("nav_reload", "click");
                    e.Handled = true;
                }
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
            Point pt = e.GetPosition(_viewportHost);
            ThreadPool.QueueUserWorkItem(_ =>
            {
                try
                {
                    _client.Call("input.click", new Dictionary<string, object>
                    {
                        { "x", pt.X },
                        { "y", pt.Y },
                        { "button", 0 }
                    });
                }
                catch { }
            });
        }

        private void OnViewportMouseMove(object sender, MouseEventArgs e)
        {
            if (_client == null || _viewportHost == null) return;
            Point pt = e.GetPosition(_viewportHost);
            ThreadPool.QueueUserWorkItem(_ =>
            {
                try
                {
                    _client.Call("input.hover", new Dictionary<string, object>
                    {
                        { "x", pt.X },
                        { "y", pt.Y }
                    });
                }
                catch { }
            });
        }

        private void OnViewportMouseWheel(object sender, MouseWheelEventArgs e)
        {
            if (_client == null) return;
            double dy = -e.Delta * 0.5;
            ThreadPool.QueueUserWorkItem(_ =>
            {
                try
                {
                    _client.Call("input.scroll", new Dictionary<string, object>
                    {
                        { "dx", 0.0 },
                        { "dy", dy }
                    });
                }
                catch { }
            });
        }

        private void OnViewportSizeChanged(object sender, SizeChangedEventArgs e)
        {
            if (_client == null) return;
            int w = (int)Math.Round(e.NewSize.Width);
            int h = (int)Math.Round(e.NewSize.Height);
            if (w < 100 || h < 100 || (w == _lastResizeW && h == _lastResizeH)) return;
            _lastResizeW = w;
            _lastResizeH = h;
            ThreadPool.QueueUserWorkItem(_ =>
            {
                try
                {
                    _client.Call("viewport.resize", new Dictionary<string, object>
                    {
                        { "width", w },
                        { "height", h },
                        { "scale", 1.0 }
                    });
                }
                catch { }
            });
        }

        private void OnClosed(object sender, EventArgs e)
        {
            if (_client != null) _client.Dispose();
        }
    }
}
