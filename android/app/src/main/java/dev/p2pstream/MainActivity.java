package dev.p2pstream;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Bundle;
import android.view.WindowManager;
import android.webkit.JavascriptInterface;
import android.webkit.PermissionRequest;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import mobile.App;
import mobile.Mobile;

import java.util.Arrays;

public final class MainActivity extends Activity {
    private static final int CAPTURE_REQUEST = 1;
    private App app;
    private WebView web;
    private Uri origin;
    private PermissionRequest pendingCapture;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        try {
            app = Mobile.start(getFilesDir().getAbsolutePath(), BuildConfig.STUN_URI);
        } catch (Exception error) {
            new AlertDialog.Builder(this).setTitle("Could not start P2P Streaming")
                .setMessage(error.getMessage()).setPositiveButton("Close", (dialog, which) -> finish()).show();
            return;
        }
        origin = Uri.parse(app.url());
        web = new WebView(this);
        web.getSettings().setJavaScriptEnabled(true);
        web.getSettings().setDomStorageEnabled(true);
        web.getSettings().setAllowFileAccess(false);
        web.getSettings().setAllowContentAccess(false);
        web.getSettings().setMediaPlaybackRequiresUserGesture(false);
        web.addJavascriptInterface(new ShareBridge(), "AndroidShare");
        web.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return !localOrigin(request.getUrl());
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override
            public void onPermissionRequest(PermissionRequest request) {
                requestCapture(request);
            }

            @Override
            public void onPermissionRequestCanceled(PermissionRequest request) {
                if (pendingCapture == request) pendingCapture = null;
            }
        });
        FrameLayout container = new FrameLayout(this);
        container.addView(web, new FrameLayout.LayoutParams(-1, -1));
        container.setOnApplyWindowInsetsListener((view, insets) -> {
            view.setPadding(insets.getSystemWindowInsetLeft(), insets.getSystemWindowInsetTop(),
                insets.getSystemWindowInsetRight(), insets.getSystemWindowInsetBottom());
            return insets;
        });
        setContentView(container);
        web.loadUrl(app.url());
    }

    private boolean localOrigin(Uri uri) {
        return origin.getScheme().equals(uri.getScheme()) &&
            origin.getHost().equals(uri.getHost()) && origin.getPort() == uri.getPort() &&
            uri.getUserInfo() == null;
    }

    private boolean permissionsGranted() {
        return checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED &&
            checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED;
    }

    private void requestCapture(PermissionRequest request) {
        boolean captureOnly = Arrays.stream(request.getResources()).allMatch(resource ->
            resource.equals(PermissionRequest.RESOURCE_AUDIO_CAPTURE) ||
            resource.equals(PermissionRequest.RESOURCE_VIDEO_CAPTURE));
        if (!localOrigin(request.getOrigin()) || !captureOnly || pendingCapture != null) {
            request.deny();
        } else if (permissionsGranted()) {
            request.grant(request.getResources());
        } else {
            pendingCapture = request;
            requestPermissions(new String[]{Manifest.permission.CAMERA, Manifest.permission.RECORD_AUDIO}, CAPTURE_REQUEST);
        }
    }

    @Override
    public void onRequestPermissionsResult(int code, String[] permissions, int[] results) {
        super.onRequestPermissionsResult(code, permissions, results);
        if (code != CAPTURE_REQUEST || pendingCapture == null) return;
        PermissionRequest request = pendingCapture;
        pendingCapture = null;
        if (permissionsGranted()) request.grant(request.getResources());
        else request.deny();
    }

    private boolean isInvite(String text) {
        return text != null && text.startsWith("p2pstream://v1/") && text.length() < 8200;
    }

    private final class ShareBridge {
        @JavascriptInterface
        public void copy(String text) {
            if (!isInvite(text)) return;
            runOnUiThread(() -> getSystemService(ClipboardManager.class)
                .setPrimaryClip(ClipData.newPlainText("P2P Streaming invite", text)));
        }

        @JavascriptInterface
        public void send(String text) {
            if (!isInvite(text)) return;
            runOnUiThread(() -> startActivity(Intent.createChooser(
                new Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text), "Share invite")));
        }
    }

    @Override
    protected void onDestroy() {
        if (pendingCapture != null) {
            pendingCapture.deny();
            pendingCapture = null;
        }
        if (web != null) {
            ((FrameLayout) web.getParent()).removeView(web);
            web.destroy();
        }
        if (app != null) app.close();
        super.onDestroy();
    }
}
