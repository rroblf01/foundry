from django.http import JsonResponse
from django.urls import include, path

urlpatterns = [
    path("healthz", lambda request: JsonResponse({"status": "ok"})),
    path("blog/", include("blog.urls")),
]
