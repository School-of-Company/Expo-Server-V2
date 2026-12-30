# 게이트웨이 무중단 배포

Nginx 뒤에 게이트웨이 2대를 두고, 대기 중인 게이트웨이를 새 버전으로 바꿔 확인한 뒤 요청을 넘깁니다. 운영 서버에는 아직 적용하지 않았습니다.

```bash
./deploy.sh deploy <image>   # 배포
./deploy.sh rollback         # 이전 버전으로 되돌리기
./deploy.sh status           # 요청을 받는 게이트웨이와 이미지 확인
```
