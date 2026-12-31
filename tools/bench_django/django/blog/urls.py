from django.shortcuts import render
from django.urls import path

from .models import Post


def index(request):
    posts = Post.objects.filter(published=True).order_by("-created")
    return render(request, "blog/index.html", {"title": "Blog", "posts": posts})


def detail(request, slug):
    return render(request, "blog/detail.html", {"post": Post.objects.get(slug=slug)})


app_name = "blog"
urlpatterns = [
    path("", index, name="index"),
    path("<slug:slug>/", detail, name="detail"),
]
